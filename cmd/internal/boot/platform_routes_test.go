package boot

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/manish96170/draqen-api/cmd/internal/bootest"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

func TestHealthAndVersionAreServedThroughTheRouter(t *testing.T) {
	p, err := NewPlan(fake("DB_APP_DSN", bootest.DSN, "QUEUE_MODE", "postgres", "RELEASE", "r1", "GIT_SHA", "abc"), db.ProfileAPI)
	if err != nil {
		t.Fatal(err)
	}
	app, err := p.Build(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Close(context.Background()) })
	mux := http.NewServeMux()
	app.Router.Mount(mux)
	for path, want := range map[string]string{"/v1/health": "ok", "/v1/version": "abc"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		var body map[string]string
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		if rec.Code != http.StatusOK || (body["status"] != want && body["git_sha"] != want) {
			t.Errorf("%s: %d %s", path, rec.Code, rec.Body)
		}
	}
}

func TestReadyIs503WhenTheDatabaseIsUnreachable(t *testing.T) {
	p, err := NewPlan(fake("DB_APP_DSN", bootest.DSN, "QUEUE_MODE", "postgres"), db.ProfileAPI)
	if err != nil {
		t.Fatal(err)
	}
	app, err := p.Build(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Close(context.Background()) })
	mux := http.NewServeMux()
	app.Router.Mount(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/health/ready", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("ready: %d %s", rec.Code, rec.Body)
	}
}
