//go:build dbtest

package db_test

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"
)

const runLabel = "draqen-bouncer-run"

var fullID = regexp.MustCompile(`^[0-9a-f]{64}$`)

// res is one container or network created by this run. It is removed only by the full id Docker returned at creation (an id names exactly
// one object and cannot be taken over by a later object of the same name). If the creation was cut short before an id was seen, the object
// is found again by this run's random token label and removed by the id of that match, never by name alone.
type res struct {
	kind, name, token string
	mu                sync.Mutex
	id                string
	maybe             bool     // a creation may still be in flight at the daemon
	attached          []string // endpoints this run connected to a network; only these are ever disconnected
}

func (r *res) create(args ...string) (string, error) {
	r.mu.Lock()
	r.maybe = true
	r.mu.Unlock()
	out, err := docker(dockerCtx, bouncerRunTimeout, args...)
	for _, ln := range strings.Fields(out) {
		if fullID.MatchString(ln) { // an id that was printed names a real object even when the command then failed
			r.mu.Lock()
			r.id, r.maybe = ln, false
			r.mu.Unlock()
			if err != nil {
				return out, err
			}
			return out, nil
		}
	}
	if err != nil {
		return out, err
	}
	return out, errors.New("no object id in the create output")
}

func (r *res) attach(id string) { r.mu.Lock(); r.attached = append(r.attached, id); r.mu.Unlock() }

func (r *res) cmds() (list, inspect, rm []string) {
	if r.kind == "network" {
		return []string{"network", "ls", "--format", "{{.ID}} {{.Name}}"}, []string{"network", "inspect", "-f", `{{index .Labels "` + runLabel + `"}}`}, []string{"network", "rm"}
	}
	return []string{"ps", "-a", "--format", "{{.ID}} {{.Names}}"}, []string{"inspect", "-f", `{{index .Config.Labels "` + runLabel + `"}}`}, []string{"rm", "-fv"}
}

// remove deletes the object. While a creation may be in flight it keeps looking for a few seconds, so a late create is caught too.
func (r *res) remove() error {
	r.mu.Lock()
	id, att, passes := r.id, append([]string(nil), r.attached...), 1
	fromCreate := id != ""
	if id == "" && r.maybe {
		passes = 6
	}
	r.mu.Unlock()
	list, inspect, rm := r.cmds()
	var lerr error
	for i := 0; i < passes; i++ {
		if id == "" {
			var found []string
			out, err := dockerBG(append(list, "--no-trunc", "--filter", "label="+runLabel+"="+r.token)...)
			lerr = err
			for _, ln := range strings.Split(out, "\n") {
				f := strings.Fields(ln)
				if err != nil || len(f) != 2 || f[1] != r.name {
					continue
				}
				if !fullID.MatchString(f[0]) {
					lerr = fmt.Errorf("discovery of %s %s returned an id that is not a full id", r.kind, r.name)
				} else {
					found = append(found, f[0])
				}
			}
			if len(found) > 1 {
				return fmt.Errorf("discovery of %s %s is ambiguous (%d matches); nothing removed", r.kind, r.name, len(found))
			}
			if len(found) == 1 {
				id = found[0]
			}
		}
		if id != "" {
			return r.removeID(id, att, inspect, rm, !fromCreate)
		}
		if i+1 < passes {
			time.Sleep(500 * time.Millisecond)
		}
	}
	if lerr != nil {
		return fmt.Errorf("cannot establish whether %s %s exists: %v", r.kind, r.name, lerr)
	}
	return nil
}

// removeID removes by id; an id found through discovery must also carry this run's token, an id printed by our own create is proof enough.
func (r *res) removeID(id string, att, inspect, rm []string, verify bool) error {
	out, err := dockerBG(append(inspect, id)...)
	if err != nil {
		if absent(out) {
			return nil
		}
		return fmt.Errorf("inspect %s %s: %v", r.kind, r.name, err)
	}
	if verify && out != r.token {
		return nil
	}
	for _, a := range att {
		_, _ = dockerBG("network", "disconnect", "-f", id, a)
	}
	if out, err := dockerBG(append(rm, id)...); err != nil && !absent(out) {
		return fmt.Errorf("remove %s %s: %v: %s", r.kind, r.name, err, out[:min(len(out), 200)])
	}
	return nil
}
