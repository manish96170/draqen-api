package partitions

// Coded is an error with a stable code for alerts and callers; errors.Is matches on the code.
type Coded struct {
	Code  string
	Msg   string
	Cause error
}

func (e *Coded) Error() string {
	if e.Cause != nil {
		return e.Code + ": " + e.Msg + ": " + e.Cause.Error()
	}
	return e.Code + ": " + e.Msg
}

func (e *Coded) Unwrap() error { return e.Cause }

func (e *Coded) Is(target error) bool {
	t, ok := target.(*Coded)
	return ok && t.Code == e.Code
}

// ErrLockTimeout: the table lock was not granted within LockTimeout on any attempt. Nothing was created; the next run tries again.
// ErrBoundsMismatch: a partition of the expected name exists with other bounds (or is not a partition of the table); the job never fixes it by itself.
// ErrDefaultHasRows: the DEFAULT partition holds rows that belong in the range to create, so Postgres refuses the partition. Nothing was changed and no row was moved:
// the write gate already reports the table (system.partition_default_used); a person runs `dq migrate rehome <table>` (docs/runbooks/partitions.md).
var (
	ErrLockTimeout    = &Coded{Code: "partition_lock_timeout"}
	ErrBoundsMismatch = &Coded{Code: "partition_bounds_mismatch"}
	ErrDefaultHasRows = &Coded{Code: "partition_default_has_rows"}
)
