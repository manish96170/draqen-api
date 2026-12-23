//go:build dbtest

package customers

import "fmt"

func fmtSscan(line string, ms *float64) (int, error) {
	return fmt.Sscanf(line, "Execution Time: %f ms", ms)
}
