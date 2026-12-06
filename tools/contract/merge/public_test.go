package merge

import (
	"strings"
	"testing"
)

func TestPublicDropsInternalOperationsAndOrphans(t *testing.T) {
	internal := strings.Replace(mod("/hook", "post", "inboundHook", "  schemas:\n    HookBody: {type: object}\n    Shared: {type: object}\n"),
		"      tags: [t]", "      x-internal: true\n      tags: [t]", 1)
	pub := mod("/x", "get", "getA", "  schemas:\n    Thing: {type: object}\n    Unused: {type: object}\n")
	out, err := render(t, map[string]string{"a.yaml": internal, "b.yaml": pub})
	if err != nil {
		t.Fatal(err)
	}
	full, public := string(out[FileOpenAPIYAML]), string(out[FilePublicYAML])
	for _, want := range []string{"inboundHook", "HookBody", "Unused"} {
		if !strings.Contains(full, want) {
			t.Fatalf("full file lacks %s", want)
		}
	}
	for _, gone := range []string{"inboundHook", "/hook", "HookBody", "Unused", "Thing", "format: uuid"} {
		if strings.Contains(public, gone) {
			t.Fatalf("public file still has %s:\n%s", gone, public)
		}
	}
	for _, kept := range []string{"getA", "NotFound:", "Problem:", "bearerAuth:"} {
		if !strings.Contains(public, kept) {
			t.Fatalf("public file lacks %s:\n%s", kept, public)
		}
	}
}

func TestOperationsJSONListsEveryOperationID(t *testing.T) {
	out, err := render(t, map[string]string{"a.yaml": mod("/x", "get", "getA", ""), "b.yaml": mod("/y", "post", "createB", "")})
	if err != nil {
		t.Fatal(err)
	}
	j := string(out[FileOperations])
	for _, id := range []string{`"operation_id": "getA"`, `"operation_id": "createB"`} {
		if !strings.Contains(j, id) {
			t.Fatalf("operations.json lacks %s:\n%s", id, j)
		}
	}
	if strings.Index(j, "createB") > strings.Index(j, "getA") {
		t.Fatal("operations are not ordered by operationId")
	}
}
