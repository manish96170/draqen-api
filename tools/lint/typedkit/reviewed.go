package typedkit

import (
	"fmt"
	"go/types"
	"sort"
	"strings"
	"time"

	"github.com/manish96170/draqen-api/tools/lint/lintkit"
)

// ReviewedStartup lists functions that are documented as run-from-init only and have no caller in the module yet, so the call graph
// cannot prove it. It is the one narrow, explicit exception to the startup proof and needs owner approval (module-relative path
// and function name). Remove a row as soon as a real init caller exists.
var ReviewedStartup = map[string]Reviewed{
	"internal/platform/apperr.RegisterConstraint": {"doc: call it from package init; no caller until the adapters register their constraints", "F00", "2027-03-31"},
	"internal/platform/obs.Configure":             {"doc: call once at boot; no caller until the bootstrap main exists", "F00", "2027-03-31"},
	"internal/platform/obs.SetTracerProvider":     {"bootstrap installs the provider; no caller until the bootstrap main exists", "F00", "2027-03-31"},
	"internal/platform/events.Configure":          {"doc: boot-time wiring; no caller until the bootstrap main exists", "F00", "2027-03-31"},
}

// Reviewed is one ReviewedStartup row: why it is accepted, who owns burning it down, and the last day (YYYY-MM-DD) it may stay.
type Reviewed struct{ Reason, Owner, Expires string }

// admitReviewed makes a reviewed function a startup root only while its premise holds (valid, unexpired row; no caller and no
// use as a value anywhere in the module). Every other case is returned as a problem and the function stays a plain function,
// so the violation it hides is reported. Rows whose package is not in this world belong to another root and are skipped.
func admitReviewed(w *World, found map[*types.Func]string, callers map[*types.Func][]callEdge, loose, roots map[*types.Func]bool, now time.Time) []string {
	var out []string
	have := map[string]bool{}
	for fn, key := range found {
		have[key] = true
		r := ReviewedStartup[key]
		switch exp, err := lintkit.Expired(r.Expires, now); {
		case r.Owner == "":
			out = append(out, key+": owner is mandatory")
		case err != nil:
			out = append(out, key+": "+err.Error())
		case exp:
			out = append(out, fmt.Sprintf("%s: row expired on %s: fix the code and drop the row, or renew it", key, r.Expires))
		case len(callers[fn]) > 0 || loose[fn]:
			out = append(out, key+": stale row, the function now has a caller or is used as a value: remove the row and let the call graph prove it")
		default:
			roots[fn] = true
		}
	}
	pkgs := map[string]bool{}
	for _, p := range w.Pkgs {
		pkgs[strings.TrimPrefix(p.Path, w.Mod+"/")] = true
	}
	for key := range ReviewedStartup {
		if dot := strings.LastIndex(key, "."); dot > 0 && pkgs[key[:dot]] && !have[key] {
			out = append(out, key+": stale row, no such top-level function")
		}
	}
	sort.Strings(out)
	return out
}

// Check returns the problems of the reviewed-startup rows against this world; the lints that use Startup fail closed on it.
func (s *Startup) Check() error {
	if len(s.problems) == 0 {
		return nil
	}
	return fmt.Errorf("typedkit.ReviewedStartup:\n\t%s", strings.Join(s.problems, "\n\t"))
}
