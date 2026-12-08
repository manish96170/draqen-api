package segment

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

var goldenOpt = Options{TeamKeys: map[string]struct{}{"DQ": {}}}

func TestGoldenDocs(t *testing.T) {
	for _, name := range []string{"tables", "lists", "tasks", "unicode"} {
		for _, m := range bothModes {
			doc, err := os.ReadFile(filepath.Join("testdata", name+".json"))
			if err != nil {
				t.Fatal(err)
			}
			o := goldenOpt
			o.Mode = m
			ex := mustExtract(t, string(doc), o)
			gold := name + ".plain.golden"
			if m == XML {
				gold = name + ".xml.golden"
			}
			want, err := os.ReadFile(filepath.Join("testdata", gold))
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Join(sources(ex), "\n") + "\n"; got != string(want) {
				t.Errorf("%s %s:\n got %s\nwant %s", name, gold, got, want)
			}
			if got := mustRebuild(t, ex, sources(ex)); !reflect.DeepEqual(decode(t, got), decode(t, string(doc))) {
				t.Errorf("%s identity:\n got %s\nwant %s", name, got, doc)
			}
		}
	}
}
