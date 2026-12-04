//go:build dbtest

package lockorder

import (
	"os"
	"regexp"
	"strings"
)

// shipped returns a bump statement of internal/platform/authzepoch as the suite runs it, read from the source so the suite cannot drift from the code:
// the statement parameters become the workspace of the context and the member of the fixture.
func shipped(name string) string {
	src, err := os.ReadFile("../../internal/platform/authzepoch/bump.go")
	if err != nil {
		panic(err)
	}
	m := regexp.MustCompile("(?s)const " + name + " = `(.*?)`").FindSubmatch(src)
	if m == nil {
		panic("authzepoch: statement " + name + " not found")
	}
	r := strings.NewReplacer("$1::uuid", "current_setting('app.workspace_id')::uuid", "$2::uuid[]", "ARRAY['00000000-0000-0000-0000-000000000001'::uuid]")
	return strings.Join(strings.Fields(r.Replace(string(m[1]))), " ")
}
