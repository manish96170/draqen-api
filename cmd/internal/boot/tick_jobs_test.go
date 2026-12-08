package boot

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/queue"
	"github.com/manish96170/draqen-api/internal/platform/scheduler"
)

type recQueue struct {
	queue.Queue
	got []queue.Message
	err error
}

func (q *recQueue) Publish(_ context.Context, m ...queue.Message) error {
	q.got = append(q.got, m...)
	return q.err
}

func TestJobsRepublisherPublishesAPointerKeyedByTheJobID(t *testing.T) {
	q := &recQueue{}
	id, ws := uuid.New(), uuid.New()
	send := JobsRepublisher(q)
	if err := send(context.Background(), scheduler.PendingJob{ID: id, Workspace: ws, Queue: "jobs-bulk", Kind: "bulk.apply", GroupKey: "g1"}); err != nil {
		t.Fatal(err)
	}
	if err := send(context.Background(), scheduler.PendingJob{ID: id, Queue: "jobs-index", Kind: "index.sync"}); err != nil {
		t.Fatal(err)
	}
	m := q.got[0]
	if m.Queue != "jobs-bulk" || m.Kind != "bulk.apply" || m.WorkspaceID != ws || m.GroupKey != "g1" || m.DedupeKey != id.String() ||
		string(m.Payload) != `{"job_id":"`+id.String()+`","v":1}` {
		t.Errorf("message %+v %s", m, m.Payload)
	}
	if g := q.got[1]; g.GroupKey != id.String() || g.WorkspaceID != uuid.Nil {
		t.Errorf("a job without a group is its own group: %+v", g)
	}
}

func TestJobsRepublisherReturnsThePublishError(t *testing.T) {
	boom := errors.New("sqs down")
	if err := JobsRepublisher(&recQueue{err: boom})(context.Background(), scheduler.PendingJob{ID: uuid.New()}); !errors.Is(err, boom) {
		t.Fatalf("%v", err)
	}
}

func TestTickJobsDispatcherIsSetOnlyInSQSMode(t *testing.T) {
	app := &bootstrap.App{Queue: &recQueue{}}
	for mode, want := range map[bootstrap.QueueMode]bool{bootstrap.QueueSQS: true, bootstrap.QueuePostgres: false} {
		p := &Plan{Settings: bootstrap.Settings{Queue: mode}}
		if got := TickJobsDispatcher(app, p) != nil; got != want {
			t.Errorf("%v: set=%v", mode, got)
		}
		if got := TickReapFunc(app, p) != nil; got != want {
			t.Errorf("%v: the reaper must come with the republisher, set=%v", mode, got)
		}
	}
}
