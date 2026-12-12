package gates

import (
	"errors"
	"fmt"
)

var (
	// ErrNonInteractive: a rule, git, macro or import change failed a gate. The caller rolls back (no partial write); errors.Is matches NonInteractiveError.
	ErrNonInteractive = errors.New("gates: non-interactive change failed a gate")
	// ErrBadDeps: NewEvaluator was given a nil required port.
	ErrBadDeps = errors.New("gates: evaluator needs a registry, loader, matcher and policy")
	// ErrDuplicateType: a gate type key was registered twice.
	ErrDuplicateType = errors.New("gates: gate type registered twice")
	// ErrRegistryDrift: the registry and the gate_types table disagree (boot self-check).
	// ErrNoJob: a bypass has no job id, so gate.bypassed cannot be ordered per job.
	ErrNoJob = errors.New("gates: bypass needs Change.JobID")
	// ErrUnstaged: Outcome.Err found an override or bypass that Stage did not record.
	ErrUnstaged      = errors.New("gates: override or bypass not staged, call Outcome.Stage in the issue transaction")
	ErrRegistryDrift = errors.New("gates: registry differs from gate_types")
)

// NonInteractiveError carries the failures of a non-interactive change so the caller can mark its run failed (Q10).
type NonInteractiveError struct {
	Via      string
	Failures []GateFailure
}

func (e *NonInteractiveError) Error() string {
	return fmt.Sprintf("gates: %s change failed %d gate(s)", e.Via, len(e.Failures))
}

func (e *NonInteractiveError) Is(t error) bool { return t == ErrNonInteractive }

// Err is nil for a pass and for an interactive failure (which becomes a 422 prompt); for a non-interactive failure it returns the error the
// caller returns from its transaction, so nothing of the change is written (Q10).
func (o *Outcome) Err(via string) error {
	if o == nil {
		return nil
	}
	if o.Pending() {
		return ErrUnstaged
	}
	if !o.NonInteractive {
		return nil
	}
	return &NonInteractiveError{Via: via, Failures: o.Failures}
}
