package vocab

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/manish96170/draqen-api/tools/gen/catverify"
)

// Names is the closed vocabulary of the merged catalogues.
type Names struct {
	Atoms, Events, Entitlements map[string]bool
}

// ReadMerged re-verifies (when verify is set) and reads one merged catalogue file.
func ReadMerged(catalog, name string, verify bool) (file string, src []byte, err error) {
	if verify {
		if err = catverify.Merged(catalog, name); err != nil {
			return "", nil, err
		}
	}
	file = filepath.Join(catalog, name)
	if src, err = os.ReadFile(filepath.Clean(file)); err != nil {
		return file, nil, fmt.Errorf("read catalogue: %w (pass -catalog)", err)
	}
	return file, src, nil
}

// Load decodes both merged catalogues with the same decoders the generators use.
func Load(catalog string, verify bool) (Names, error) {
	v := Names{map[string]bool{}, map[string]bool{}, map[string]bool{}}
	pf, psrc, err := ReadMerged(catalog, "permissions.merged.yaml", verify)
	if err != nil {
		return v, err
	}
	pc, err := ParsePermissions(pf, psrc)
	if err != nil {
		return v, err
	}
	ef, esrc, err := ReadMerged(catalog, "events.merged.yaml", verify)
	if err != nil {
		return v, err
	}
	events, err := ParseEvents(ef, esrc)
	if err != nil {
		return v, err
	}
	for _, a := range pc.Atoms {
		v.Atoms[a.ID] = true
	}
	for _, k := range pc.Entitlements {
		v.Entitlements[k.Key] = true
	}
	for _, e := range events {
		v.Events[e.Type] = true
	}
	return v, nil
}
