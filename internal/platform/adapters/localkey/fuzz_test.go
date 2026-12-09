package localkey

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/ports"
)

func FuzzUnwrapNeverOpensForeignBytes(f *testing.F) {
	fx := newFixture(f, "k")
	_, w, _ := fx.box.GenerateDEK(bg, "k", []byte("c"))
	f.Add(w, []byte("c"))
	f.Add(w[:20], []byte(""))
	f.Add([]byte{}, []byte("c"))
	f.Add(append([]byte{1, 0, 0, 0, 9}, w[5:]...), []byte("c"))
	f.Fuzz(func(t *testing.T, wrapped, aad []byte) {
		dek, err := fx.box.Unwrap(bg, "k", wrapped, aad)
		if err == nil {
			if string(wrapped) != string(w) || string(aad) != "c" {
				t.Fatal("foreign input opened")
			}
			return
		}
		if k := ports.KindOf(err); k != ports.KindIntegrity {
			t.Fatalf("kind %s", k)
		}
		if dek != nil {
			t.Fatal("key returned with error")
		}
	})
}
