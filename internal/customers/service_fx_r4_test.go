package customers

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"math"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var b bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&b, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	return &b
}

// R4-1: the inline overflow is logged after the commit only: a failure later in the same transaction logs nothing, a success logs once.
func TestInlineOverflowIsLoggedAfterCommitOnly(t *testing.T) {
	buf := captureLog(t)
	f := newFakeFX("USD")
	tableOf(t, f, "USD", map[string]string{"EUR": "0.5"})
	s := &Service{opt: Options{FX: f, Notifier: f, Enqueue: f.enqueue}}
	d := &testkit.DB{}
	boom := errors.New("later failure")
	run := func(fail bool) error {
		return d.WithTx(context.Background(), db.TxOptions{Workspace: wsRebase}, func(ctx context.Context, tx db.Tx) error {
			cur, arr := "EUR", int64(math.MaxInt64)
			c := Customer{ID: uuid.New(), WorkspaceID: wsRebase, ARRCents: &arr, Currency: &cur}
			if err := s.rebase(ctx, tx, &c, true); err != nil {
				return err
			}
			if fail {
				return boom
			}
			return nil
		})
	}
	if err := run(true); !errors.Is(err, boom) || strings.Contains(buf.String(), "overflows") {
		t.Fatalf("rolled back write logged: %v %q", err, buf.String())
	}
	if err := run(false); err != nil || strings.Count(buf.String(), "overflows") != 1 {
		t.Fatalf("%v %q", err, buf.String())
	}
}

// R4-2: the follow-up group key names the workspace.
func TestFollowUpGroupKeyIsPerWorkspace(t *testing.T) {
	f := newFakeFX("USD")
	seedFX(f, 1)
	tableOf(t, f, "USD", rates4)
	_ = rebaseJob(t, f, 0).Run(context.Background(), jobs.Run{Workspace: wsRebase})
	if len(f.EnqGroup) != 1 || f.EnqGroup[0] != DemandReconcileKind+":"+wsRebase.String() {
		t.Fatalf("%v", f.EnqGroup)
	}
}

// R4-3: a write that sets no ARR, or clears it, does not load the FX settings.
func TestWritesWithoutARRDoNotLoadFXSettings(t *testing.T) {
	f := newFakeFX("USD")
	f.LoadErr = errors.New("settings down")
	s := &Service{opt: Options{FX: f, Notifier: f, Enqueue: f.enqueue}}
	tx := &testkit.Tx{}
	create := Customer{ID: uuid.New(), WorkspaceID: wsRebase}
	if err := s.rebase(context.Background(), tx, &create, false); err != nil {
		t.Fatalf("create without ARR: %v", err)
	}
	clr := Customer{ID: uuid.New(), WorkspaceID: wsRebase, Version: 3}
	if err := s.rebase(context.Background(), tx, &clr, true); err != nil {
		t.Fatalf("clear: %v", err)
	}
	if len(f.Enqueued) != 1 || !strings.Contains(f.EnqPayload[0], `"mode":"edit"`) {
		t.Fatalf("the clear still queues its edit job: %v", f.Enqueued)
	}
	arr, cur := int64(1), "EUR"
	set := Customer{ID: uuid.New(), WorkspaceID: wsRebase, ARRCents: &arr, Currency: &cur}
	if err := s.rebase(context.Background(), tx, &set, true); err == nil {
		t.Fatal("setting an ARR needs the table")
	}
}
