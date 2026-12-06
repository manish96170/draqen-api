//go:build unix

package merge

import "syscall"

// openFlags: never follow a final symlink and never block on a special file; the descriptor is checked with Stat after opening.
const openFlags = syscall.O_RDONLY | syscall.O_NONBLOCK | syscall.O_NOFOLLOW
