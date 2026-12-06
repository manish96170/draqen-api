//go:build !unix

package merge

import "os"

const openFlags = os.O_RDONLY
