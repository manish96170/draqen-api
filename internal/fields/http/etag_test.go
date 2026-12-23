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
	hidden := deps(t, &gate{}, matrix{allow: map[string]bool{"title": true}}, fieldshttp.Facts{}, types{})
	h1, _ := call(t, fieldshttp.GetCreateConfig(hidden), "")
	hidden.Cache.(cache).e.Items[0].RequiredMode = "always" // priority: hidden from this caller
	hidden.Cache.(cache).e.ETag = "folded-changed"
	h2, _ := call(t, fieldshttp.GetCreateConfig(hidden), "")
	if h1.Headers.Get("Etag") != h2.Headers.Get("Etag") {
		t.Fatal("a change to a hidden field changed the etag")
	}
	if r, _ := call(t, fieldshttp.GetCreateConfig(hidden), h1.Headers.Get("Etag")); r.Status != http.StatusNotModified {
		t.Fatal("want 304 after a hidden-field change")
	}
	hidden.Cache.(cache).e.Items[1].LabelI18n = map[string]string{"en": "Name"} // title: visible
	h3, _ := call(t, fieldshttp.GetCreateConfig(hidden), "")
	if h3.Headers.Get("Etag") == h1.Headers.Get("Etag") {
		t.Fatal("a change to a visible field must change the etag")
	}
	n, _ := call(t, fieldshttp.GetCreateConfig(deps(t, &gate{}, matrix{allow: map[string]bool{"title": true}}, fieldshttp.Facts{}, types{})), "")
	if n.Headers.Get("Etag") == a.Headers.Get("Etag") {
		t.Fatal("etag must change with the caller view")
	}
}
