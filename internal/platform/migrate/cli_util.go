package migrate

import (
	"fmt"
	"io"
	"strings"
)

func printRecords(out io.Writer, cmd string, recs []Record) {
	for _, rec := range recs {
		_, _ = fmt.Fprintf(out, "%s %s %d %s\n", cmd, rec.Module, rec.Version, rec.Name)
	}
}

// reorder moves flags after positional arguments to the front so `new issues add_x -phase expand` works.
func reorder(a []string) []string {
	var flags, pos []string
	for i := 0; i < len(a); i++ {
		switch {
		case strings.HasPrefix(a[i], "-") && (a[i] == "-phase" || a[i] == "-dir" || a[i] == "-release" || a[i] == "-n") && i+1 < len(a):
			flags, i = append(flags, a[i], a[i+1]), i+1
		case strings.HasPrefix(a[i], "-"):
			flags = append(flags, a[i])
		default:
			pos = append(pos, a[i])
		}
	}
	return append(flags, pos...)
}
