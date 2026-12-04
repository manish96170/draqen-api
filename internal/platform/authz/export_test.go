package authz

// LockCache holds the plan cache mutex until the returned func is called; it lets a test block an insertion deterministically.
func LockCache(a Authorizer) func() {
	c := a.(*engine).c
	c.mu.Lock()
	return c.mu.Unlock
}
