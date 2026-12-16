package publish

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
)

// rowChecks are the validation errors that need the rows: an archived workflow is not published, a live status cannot be dropped except through a
// completed deletion plan (RULE-5, 31), and a status that is not live must be new or revivable (RULE-58).
func (d *Domain) rowChecks(ctx context.Context, q db.Querier, ws uuid.UUID, wf uuid.UUID, info LiveInfo, live, next draft.Doc) ([]config.Issue, error) {
	var out []config.Issue
	if info.Archived {
		out = append(out, issue(CodeArchived, "/workflow"))
	}
	have := map[uuid.UUID]bool{}
	for _, s := range next.Statuses {
		have[s.ID] = true
	}
	for i, s := range live.Statuses {
		if !have[s.ID] {
			out = append(out, issue(draft.CodeRemoveNeedsPlan, "/statuses/removed/"+itoa(i)))
		}
	}
	rev, err := Classify(ctx, q, d.Store, ws, wf, live, next)
	if err != nil {
		return nil, err
	}
	for _, id := range rev.Blocked {
		out = append(out, issue(CodeRestoreDeleted, "/statuses/"+id.String()))
	}
	return out, nil
}

func issue(code, path string) config.Issue {
	return config.Issue{Code: code, Path: path, Message: "validation." + code}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for ; n > 0; n /= 10 {
		i--
		b[i] = byte('0' + n%10)
	}
	return string(b[i:])
}
