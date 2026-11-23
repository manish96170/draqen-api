package objectstore

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/ports"
)

func TestProxyUploadRequiresVerifyAfter(t *testing.T) {
	f, _ := newFake(t, ports.NewCaps(nil, nil))
	a, err := f.PresignUpload(context.Background(), Files, "k", time.Minute, Constraints{MaxBytes: 8, ContentType: "image/png", SHA256: strings.Repeat("a", 64)})
	if err != nil {
		t.Fatal(err)
	}
	if a.Method != MethodPutProxy || !a.VerifyAfter {
		t.Fatalf("proxy fake does not carry content type or digest, so it must report VerifyAfter: %+v", a)
	}
}
