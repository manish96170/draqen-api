package settings

import (
	"encoding/json"
	"os"
)

// ex is the registry example of data-model 03 3.29 verbatim (testdata/example.json; shell.layout is left out because its $ref has no definition, see
// TestLoadRefusesUnresolvedRefOfShellLayout) plus the fixture keys of testdata/extra.json (D-wfc-6 toggle, project scope, a plain json key, a
// non-lockable key, a key with an instance cap below its schema maximum). The database suite loads both files.
var ex = func() string {
	var all []json.RawMessage
	for _, f := range []string{"testdata/example.json", "testdata/extra.json"} {
		b, err := os.ReadFile(f)
		if err != nil {
			panic(err)
		}
		var part []json.RawMessage
		if err := json.Unmarshal(b, &part); err != nil {
			panic(err)
		}
		all = append(all, part...)
	}
	out, _ := json.Marshal(all)
	return string(out)
}()
