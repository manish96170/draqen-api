package cursorkey

import (
	"fmt"
	"strings"
	"testing"
)

func TestNothingSecretIsPrinted(t *testing.T) {
	root := rootKey("z")
	r, _ := New(root)
	derived, _ := r.DeriveKey("cycles")
	tok, _ := r.Seal("cycles", []byte("b"), []byte("p"))
	_, e1 := New([]byte("short"))
	_, e2 := r.Open("cycles", []byte("b"), tok+"x")
	_, e3 := r.Open("versions", []byte("b"), tok)
	out := fmt.Sprintf("%v %+v %#v %s %v %v %v %v", r, r, r, r, e1, e2, e3, r.CurrentID())
	for _, s := range []string{string(root), fmt.Sprintf("%x", root), fmt.Sprintf("%x", derived), string(derived)} {
		if strings.Contains(out, s) {
			t.Fatal("a key reached a formatted value")
		}
	}
}
