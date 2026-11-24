//go:build dbtest

package queue

// TestModeBroadSystemRole lets a test fixture that has not yet got the real roles migration run the adapter with a broader system role.
// It exists only in builds with the dbtest tag, never in a production binary.
func TestModeBroadSystemRole(c PGConfig) PGConfig {
	c.allowBroadSystemRole = true
	return c
}
