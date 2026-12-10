package issueviews_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/issueviews"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

type fixtureCase struct {
	Name  string          `json:"name"`
	View  json.RawMessage `json:"view"`
	User  json.RawMessage `json:"user"`
	Want  json.RawMessage `json:"want"`
	Error string          `json:"error"`
}

func decodeNum(t *testing.T, raw []byte) any {
	t.Helper()
	var v any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if err := d.Decode(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestResolveSharedFixture(t *testing.T) {
	b, err := os.ReadFile("testdata/display_resolve.json")
	if err != nil {
		t.Fatal(err)
	}
	var fx struct{ Cases []fixtureCase }
	if err := json.Unmarshal(b, &fx); err != nil {
		t.Fatal(err)
	}
	if len(fx.Cases) < 10 {
		t.Fatalf("fixture has %d cases", len(fx.Cases))
	}
	for _, c := range fx.Cases {
		t.Run(c.Name, func(t *testing.T) {
			view, user := issueviews.Display(decodeNum(t, c.View).(map[string]any)), issueviews.Display(decodeNum(t, c.User).(map[string]any))
			got, err := issueviews.Resolve(view, user)
			if c.Error != "" {
				wantPath(t, err, c.Error)
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if want := decodeNum(t, c.Want); !reflect.DeepEqual(map[string]any(got), want) {
				t.Fatalf("got %v want %v", got, want)
			}
		})
	}
}

func wantPath(t *testing.T, err error, path string) {
	t.Helper()
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != apperr.CodeValidationFailed {
		t.Fatalf("want validation_failed, got %v", err)
	}
	for _, f := range ae.Fields {
		if f.Path == path {
			return
		}
	}
	t.Fatalf("no field error at %s: %+v", path, ae.Fields)
}

func TestResolveDoesNotAlias(t *testing.T) {
	view := issueviews.Display{"board": map[string]any{"column_by": "status"}}
	user := issueviews.Display{"board": map[string]any{"hide_empty_columns": true}}
	got, err := issueviews.Resolve(view, user)
	if err != nil {
		t.Fatal(err)
	}
	got["board"].(map[string]any)["column_by"] = "mutated"
	if view["board"].(map[string]any)["column_by"] != "status" {
		t.Fatal("result aliases the view display")
	}
	if len(user["board"].(map[string]any)) != 1 {
		t.Fatal("result aliases the override")
	}
}

func TestParseDisplayRejects(t *testing.T) {
	big := `{"columns":[` + strings.Repeat(`{"key":"k"},`, 41) + `{"key":"k"}]}`
	cases := map[string]string{
		`{"layout":`:                           "display",
		`null`:                                 "display",
		`[]`:                                   "display",
		`{} {}`:                                "display",
		`{"v":2}`:                              "display.v",
		`{"group_by":["a","b","c"]}`:           "display.group_by",
		`{"order_by":[1]}`:                     "display.order_by[0]",
		`{"columns":[{"visible":true}]}`:       "display.columns[0].key",
		`{"columns":[{"key":"a","width":10}]}`: "display.columns[0].width",
		`{"columns":[{"key":"a","extra":1}]}`:  "display.columns[0].extra",
		`{"board":{"wip_limits":{"s":0}}}`:     "display.board.wip_limits.s",
		`{"graph":{"edge_types":["x"]}}`:       "display.graph.edge_types[0]",
		`{"graph":{"hops":1.5}}`:               "display.graph.hops",
		`{"table":{"frozen_columns":4}}`:       "display.table.frozen_columns",
		`{"density":null}`:                     "display.density",
		big:                                    "display.columns",
	}
	for in, path := range cases {
		_, err := issueviews.ParseDisplay([]byte(in), "display")
		wantPath(t, err, path)
	}
}

func TestParseDisplayAccepts(t *testing.T) {
	ok := `{"v":1,"layout":"board","group_by":["status"],"columns":[{"key":"a","width":null}],"board":{"swimlane":null,"wip_limits":{"s":2}},"graph":{"root":null,"hops":4}}`
	if _, err := issueviews.ParseDisplay([]byte(ok), "display"); err != nil {
		t.Fatal(err)
	}
}

func TestParseDisplaySizeLimit(t *testing.T) {
	var sb strings.Builder
	sb.WriteString(`{"board":{"card_fields":[`)
	for i := 0; i < 40; i++ {
		sb.WriteString(`"` + strings.Repeat("x", 64) + `",`)
	}
	sb.WriteString(`"x"],"collapsed_columns":[`)
	for i := 0; i < 99; i++ {
		sb.WriteString(`"` + strings.Repeat("y", 200) + `",`)
	}
	sb.WriteString(`"y"]}}`)
	_, err := issueviews.ParseDisplay([]byte(sb.String()), "display")
	if err == nil {
		t.Fatal("over 16 KiB accepted")
	}
}

func TestCheckCollapsed(t *testing.T) {
	if err := issueviews.CheckCollapsed([]string{"a", "b"}); err != nil {
		t.Fatal(err)
	}
	if err := issueviews.CheckCollapsed(make([]string, 501)); err == nil {
		t.Fatal("501 groups accepted")
	}
	if err := issueviews.CheckCollapsed([]string{strings.Repeat("x", 201)}); err == nil {
		t.Fatal("long group accepted")
	}
}
