//go:build dbtest

package db_test

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"
)

const runLabel = "draqen-bouncer-run"

var (
	cleanupTimeout          = 20 * time.Second
	bouncerRunTimeout       = 90 * time.Second
	dockerCtx, cancelDocker = context.WithCancel(context.Background())
	inflight                sync.WaitGroup
	fullID                  = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// docker runs one command bounded by timeout. Creation commands pass parent = dockerCtx so a signal cancels them; the signal path waits
// (inflight) for them to end before it removes anything, so a removal cannot overtake a creation.
func docker(parent context.Context, timeout time.Duration, args ...string) (string, error) {
	inflight.Add(1)
	defer inflight.Done()
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.WaitDelay = 2 * time.Second
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func dockerBG(args ...string) (string, error) {
	return docker(context.Background(), cleanupTimeout, args...)
}

func waitDocker() {
	done := make(chan struct{})
	go func() { inflight.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
	}
}

func absent(out string) bool {
	o := strings.ToLower(out)
	return strings.Contains(o, "no such") || strings.Contains(o, "not found")
}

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
	if err != nil {
		return out, err
	}
	for _, ln := range strings.Fields(out) {
		if fullID.MatchString(ln) {
			r.mu.Lock()
			r.id, r.maybe = ln, false
			r.mu.Unlock()
			return out, nil
		}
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
	if id == "" && r.maybe {
		passes = 6
	}
	r.mu.Unlock()
	list, inspect, rm := r.cmds()
	for i := 0; i < passes; i++ {
		if id == "" {
			out, err := dockerBG(append(list, "--filter", "label="+runLabel+"="+r.token)...)
			if err == nil {
				for _, ln := range strings.Split(out, "\n") {
					if f := strings.Fields(ln); len(f) == 2 && f[1] == r.name && fullID.MatchString(f[0]) {
						id = f[0]
					}
				}
			}
		}
		if id != "" {
			return r.removeID(id, att, inspect, rm)
		}
		if i+1 < passes {
			time.Sleep(500 * time.Millisecond)
		}
	}
	return nil
}

func (r *res) removeID(id string, att, inspect, rm []string) error {
	out, err := dockerBG(append(inspect, id)...)
	if err != nil {
		if absent(out) {
			return nil
		}
		return fmt.Errorf("inspect %s %s: %v", r.kind, r.name, err)
	}
	if out != r.token {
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
