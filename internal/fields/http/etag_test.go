package fieldshttp_test

import (
	"net/http"
	"testing"

	fieldshttp "github.com/manish96170/draqen-api/internal/fields/http"
)

func TestETagStableAcrossUnrelatedEpochBump(t *testing.T) {
	d := deps(t, &gate{}, all, fieldshttp.Facts{}, types{})
	a, _ := call(t, fieldshttp.GetCreateConfig(d), "")
	d.Cache = d.Cache.(cache).at(9)
	b, _ := call(t, fieldshttp.GetCreateConfig(d), "")
	if a.Headers.Get("Etag") != b.Headers.Get("Etag") {
		t.Fatal("etag changed with the workspace epoch alone")
	}
	if r, _ := call(t, fieldshttp.GetCreateConfig(d), a.Headers.Get("Etag")); r.Status != http.StatusNotModified {
		t.Fatal("want 304 after an unrelated bump")
	}
	d2 := deps(t, &gate{}, all, fieldshttp.Facts{}, types{})
	d2.Cache.(cache).e.ETag = "changed"
	c, _ := call(t, fieldshttp.GetCreateConfig(d2), "")
	if c.Headers.Get("Etag") == a.Headers.Get("Etag") {
		t.Fatal("etag must change with the fold")
	}
	n, _ := call(t, fieldshttp.GetCreateConfig(deps(t, &gate{}, matrix{allow: map[string]bool{"title": true}}, fieldshttp.Facts{}, types{})), "")
	if n.Headers.Get("Etag") == a.Headers.Get("Etag") {
		t.Fatal("etag must change with the caller view")
	}
}
