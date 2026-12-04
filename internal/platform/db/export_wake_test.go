package db

// WakeRetriesForTest exposes the wake-retry counter of a DB built by Open to the external real-role suite.
func WakeRetriesForTest(d DB) int64 { return d.(*impl).wakeRetries.Load() }
