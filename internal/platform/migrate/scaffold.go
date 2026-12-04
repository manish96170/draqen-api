package migrate

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

var newNameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9_]{0,60}$`)

// scaffold writes `<dir>/<module>/<timestamp>_<name>[.contract].sql` with the required headers (`dq migrate new`).
func (c CLI) scaffold(dir, phase string, args []string, out io.Writer) error {
	if len(args) != 2 || (phase != "expand" && phase != "contract") || !newNameRE.MatchString(args[1]) {
		return errors.New("migrate: new <module> <name> [-phase expand|contract]; name is lower case letters, digits and _")
	}
	mods, files, err := Load(os.DirFS(dir))
	if err != nil {
		return err
	}
	ok := false
	for _, m := range mods {
		ok = ok || m.Name == args[0]
	}
	if !ok {
		return fmt.Errorf("migrate: %q is not a module in modules.yaml", args[0])
	}
	clk := c.Clock
	if clk == nil {
		clk = clock.System()
	}
	ver := clk.Now().UTC().Format("20060102150405")
	for _, f := range files {
		if f.Module == args[0] && itoa(f.Version) >= ver {
			return errors.New("migrate: the clock is not later than the newest file of the module; versions must increase")
		}
	}
	suffix, body := ".sql", "-- +goose Up\n"
	if phase == "contract" {
		suffix = ".contract.sql"
		body = "-- +depends: " + args[0] + "@<expand version>\n-- +goose Up\n"
	}
	text := fmt.Sprintf("-- +module: %s\n-- +phase: %s\n%s", args[0], phase, body)
	path := filepath.Join(dir, args[0], ver+"_"+args[1]+suffix)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644) //nolint:gosec // migration source file
	if err != nil {
		return err
	}
	_, werr := f.WriteString(text)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	_, _ = fmt.Fprintln(out, path)
	return werr
}
