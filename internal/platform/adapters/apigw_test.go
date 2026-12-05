package adapters

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"testing"
)

func load(t *testing.T, name string) APIGWRequest {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	var ev APIGWRequest
	if err := json.Unmarshal(b, &ev); err != nil {
		t.Fatal(err)
	}
	return ev
}

func dump(t *testing.T, r *http.Request) string {
	t.Helper()
	body, _ := io.ReadAll(r.Body)
	var hs []string
	for k, v := range r.Header {
		hs = append(hs, k+": "+strings.Join(v, ","))
	}
	sort.Strings(hs)
	return fmt.Sprintf("%s %s\nraw-path: %s\nhost: %s\nremote: %s\ncontent-length: %d\n%s\nbody:%s\n",
		r.Method, r.URL.String(), r.URL.EscapedPath(), r.Host, r.RemoteAddr, r.ContentLength, strings.Join(hs, "\n"), sp(body))
}

func TestToHTTPGolden(t *testing.T) {
	for _, tc := range []struct {
		name string
		url  bool
	}{{"apigw_v2", false}, {"function_url", true}, {"function_url_post", true}} {
		ev := load(t, tc.name)
		if ev.IsFunctionURL() != tc.url {
			t.Fatalf("%s: IsFunctionURL = %v", tc.name, ev.IsFunctionURL())
		}
		req, err := ev.ToHTTP(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		want, _ := os.ReadFile("testdata/" + tc.name + ".golden")
		got := dump(t, req)
		if got != string(want) {
			t.Fatalf("%s mismatch:\n%s\nwant:\n%s", tc.name, got, want)
		}
	}
}

func TestToHTTPRejects(t *testing.T) {
	ev := load(t, "apigw_v2")
	ev.Body = "!!notbase64"
	if _, err := ev.ToHTTP(context.Background()); err == nil {
		t.Fatal("bad base64 accepted")
	}
	ev = load(t, "apigw_v2")
	ev.RequestContext.HTTP.Method = ""
	if _, err := ev.ToHTTP(context.Background()); err == nil {
		t.Fatal("missing method accepted")
	}
	ev = load(t, "apigw_v2")
	ev.RequestContext.HTTP.SourceIP = "not-an-ip"
	req, err := ev.ToHTTP(context.Background())
	if err != nil || req.Header.Get("X-Forwarded-For") != "" {
		t.Fatalf("a client X-Forwarded-For survived without a gateway ip: %v %v", err, req.Header)
	}
}

func sp(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	return " " + string(b)
}
