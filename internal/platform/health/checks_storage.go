package health

import "context"

// ComponentStorage is the component name of the storage check.
const ComponentStorage = "storage"

// StorageCheck wraps a cheap object store probe (a bucket head) supplied by the caller.
func StorageCheck(ping func(ctx context.Context) error) Check { return Check(ping) }
