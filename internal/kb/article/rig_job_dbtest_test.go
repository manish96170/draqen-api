//go:build dbtest

package article_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/article"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

// failStore fails the slug check of the listed articles with a database-like error (a transient failure).
type failStore struct {
	article.PgStore
	bad map[uuid.UUID]bool
}

func (f failStore) SlugsTaken(ctx context.Context, q db.Querier, ws uuid.UUID, lang string, c *uuid.UUID, self uuid.UUID, cands []string) (map[string]bool, error) {
	if f.bad[self] {
		return nil, errors.New("simulated database failure")
	}
	return f.PgStore.SlugsTaken(ctx, q, ws, lang, c, self, cands)
}

// dueJobs is the due jobs of a service; the claim is the scan of the claim function, at the (fake) time of the run context.
func (r *rig) dueJobs(t *testing.T, ws uuid.UUID, svc *article.Service) article.DueJobs {
	t.Helper()
	j := article.DueJobs{Svc: svc, Backoff: []time.Duration{time.Minute, 2 * time.Minute}}
	j.Claim = func(ctx context.Context, limit int) (out []article.DueRef, err error) {
		cn := r.tdb.OwnerConn(t)
		if _, err = cn.Exec(ctx, `SELECT set_config('app.workspace_id', $1, false)`, ws.String()); err != nil {
			return nil, err
		}
		rows, err := cn.Query(ctx, `SELECT workspace_id, id FROM kb_articles WHERE workspace_id = $1 AND scheduled_publish_at <= $2 AND deleted_at IS NULL ORDER BY scheduled_publish_at, id LIMIT $3`,
			ws, clock.From(ctx).Now(), limit)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var d article.DueRef
			if err = rows.Scan(&d.WS, &d.ID); err != nil {
				return nil, err
			}
			out = append(out, d)
		}
		return out, rows.Err()
	}
	return j
}

func (r *rig) failing(t *testing.T, bad ...uuid.UUID) *article.Service {
	t.Helper()
	m := map[uuid.UUID]bool{}
	for _, b := range bad {
		m[b] = true
	}
	n := 0
	s, err := article.New(r.h, r.auth, failStore{bad: m}, func() uuid.UUID { n++; return uuid.NewSHA1(uuid.NameSpaceOID, []byte{byte(n), 'j'}) }, r.ring,
		article.PublishDeps{Settings: article.StaticSettings{}, Entitlements: article.AllowAll{}, URLs: article.PathURLs{}, Reviewers: article.StaticReviewers{}})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// scheduled makes a ready article and schedules it for at.
func (r *rig) scheduled(t *testing.T, ws uuid.UUID, title string, at time.Time) article.Article {
	t.Helper()
	a := r.ready(t, ws, title, kb.AudienceInternal, nil)
	out, err := r.svc.Publish(r.ctx, internal(ws), article.PublishInput{ID: a.ID, ExpectedVersion: a.Version, PublishAt: &at})
	if err != nil {
		t.Fatalf("schedule %s: %v", title, err)
	}
	return out
}

func (r *rig) status(t *testing.T, ws, id uuid.UUID) string {
	t.Helper()
	cn := r.tdb.OwnerConn(t)
	if _, err := cn.Exec(bg, `SELECT set_config('app.workspace_id', $1, false)`, ws.String()); err != nil {
		t.Fatal(err)
	}
	var s string
	if err := cn.QueryRow(bg, `SELECT status || CASE WHEN scheduled_publish_at IS NULL THEN '' ELSE '+scheduled' END FROM kb_articles WHERE id = $1`, id).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func runJob(j article.DueJobs, r *rig, ws uuid.UUID) error {
	return j.PublishDue(r.ctx, jobs.Run{Workspace: ws})
}
