package customers

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

var _ RequestStore = PgStore{}

func scanReq(row pgx.Row) (RequestRow, error) {
	var r RequestRow
	err := row.Scan(&r.ID, &r.WorkspaceID, &r.CustomerID, &r.ContactID, &r.Source, &r.SourceRef, &r.Title, &r.BodyJSON, &r.BodyText, &r.State, &r.NeedsPriority,
		&r.CreatedByType, &r.CreatedByID, &r.DeletedAt, &r.CreatedAt, &r.UpdatedAt, &r.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, RequestNotFound()
	}
	return r, err
}

func (PgStore) RequestGet(ctx context.Context, q db.Querier, ws, id uuid.UUID) (RequestRow, error) {
	return scanReq(q.QueryRow(ctx, sqlReqGet, ws, id))
}

func (PgStore) RequestLock(ctx context.Context, q db.Querier, ws uuid.UUID, ids []uuid.UUID) ([]RequestRow, error) {
	rows, err := q.Query(ctx, sqlReqLock, ws, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RequestRow
	for rows.Next() {
		r, err := scanReq(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (PgStore) RequestInsert(ctx context.Context, q db.Querier, r RequestRow) (RequestRow, error) {
	return scanReq(q.QueryRow(ctx, sqlReqInsert, r.ID, r.WorkspaceID, r.CustomerID, r.ContactID, r.Source, r.SourceRef, r.Title, string(r.BodyJSON), r.BodyText, r.NeedsPriority, r.CreatedByID))
}

func (PgStore) RequestSave(ctx context.Context, q db.Querier, r RequestRow) (RequestRow, error) {
	return scanReq(q.QueryRow(ctx, sqlReqSave, r.WorkspaceID, r.ID, r.ContactID, r.Title, string(r.BodyJSON), r.BodyText, r.State, r.NeedsPriority))
}

func (PgStore) RequestSetDeleted(ctx context.Context, q db.Querier, ws, id uuid.UUID, deleted bool) (RequestRow, error) {
	return scanReq(q.QueryRow(ctx, sqlReqSetDeleted, ws, id, deleted))
}

func (PgStore) ContactLock(ctx context.Context, q db.Querier, ws, customer, contact uuid.UUID) (bool, error) {
	ids, err := uuidsOf(ctx, q, sqlReqContact, ws, customer, contact)
	return len(ids) == 1, err
}

func (PgStore) LinkIssueIDs(ctx context.Context, q db.Querier, ws, request uuid.UUID) ([]uuid.UUID, error) {
	return uuidsOf(ctx, q, sqlLinkIssues, ws, request)
}

func (PgStore) LinkRequestIDs(ctx context.Context, q db.Querier, ws, issue uuid.UUID) ([]uuid.UUID, error) {
	return uuidsOf(ctx, q, sqlLinkRequests, ws, issue)
}

func (PgStore) LinkInsert2(ctx context.Context, q db.Querier, ws, request, issue, customer, by uuid.UUID) (bool, error) {
	tag, err := q.Exec(ctx, sqlLinkInsert, ws, request, issue, customer, by)
	return err == nil && tag.RowsAffected() > 0, err
}

func (PgStore) LinkRemove(ctx context.Context, q db.Querier, ws, request, issue uuid.UUID) (bool, error) {
	tag, err := q.Exec(ctx, sqlLinkRemove, ws, request, issue)
	return err == nil && tag.RowsAffected() > 0, err
}

func (PgStore) RequestLinkCount(ctx context.Context, q db.Querier, ws, request uuid.UUID) (n int, err error) {
	return n, q.QueryRow(ctx, sqlReqLinkCount, ws, request).Scan(&n)
}

func (PgStore) IssueRequestCount(ctx context.Context, q db.Querier, ws, issue uuid.UUID) (n int, err error) {
	return n, q.QueryRow(ctx, sqlIssueReqCount, ws, issue).Scan(&n)
}

func (PgStore) DropDeletedIssueLinks(ctx context.Context, q db.Querier, ws, request uuid.UUID) ([]uuid.UUID, error) {
	return uuidsOf(ctx, q, sqlDropDeleted, ws, request)
}

func (PgStore) LockIssues(ctx context.Context, q db.Querier, ws uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error) {
	return uuidsOf(ctx, q, sqlIssueShare, ws, ids)
}

func (PgStore) EnsureSupport(ctx context.Context, q db.Querier, ws uuid.UUID, ids []uuid.UUID) error {
	_, err := q.Exec(ctx, sqlSupportEnsure, ws, ids)
	return err
}

func (PgStore) LockSupport(ctx context.Context, q db.Querier, ws uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error) {
	return uuidsOf(ctx, q, sqlSupportLock, ws, ids)
}

// Rollup is RULE-26: the ids must be locked (issue rows FOR SHARE, support rows FOR UPDATE) and their support rows must exist; it is a statement of its own
// so it reads a fresh snapshot after the locks. It returns the ids whose columns changed.
func (PgStore) Rollup(ctx context.Context, q db.Querier, ws uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error) {
	return uuidsOf(ctx, q, sqlRollup, ws, ids)
}

func (PgStore) DemandOf(ctx context.Context, q db.Querier, ws, issue uuid.UUID) (d DemandRow, err error) {
	err = q.QueryRow(ctx, sqlDemandOf, ws, issue).Scan(&d.Requests, &d.Customers, &d.Revenue)
	if errors.Is(err, pgx.ErrNoRows) {
		return DemandRow{}, nil
	}
	return d, err
}

func (PgStore) MissingCurrencies(ctx context.Context, q db.Querier, ws uuid.UUID, ids []uuid.UUID) (out []string, err error) {
	rows, err := q.Query(ctx, sqlMissingCur, ws, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var c string
		if err = rows.Scan(&c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (PgStore) MoveLinks(ctx context.Context, q db.Querier, ws, source, target uuid.UUID) (int, error) {
	if _, err := q.Exec(ctx, sqlMoveDrop, ws, source, target); err != nil {
		return 0, err
	}
	tag, err := q.Exec(ctx, sqlMoveLinks, ws, source, target)
	return int(tag.RowsAffected()), err
}

func (PgStore) MergedInto(ctx context.Context, q db.Querier, ws, issue uuid.UUID) (uuid.UUID, error) {
	ids, err := uuidsOf(ctx, q, sqlMergedInto, ws, issue)
	if err != nil || len(ids) == 0 {
		return uuid.Nil, err
	}
	return ids[0], nil
}

func (PgStore) CustomerKeyShare(ctx context.Context, q db.Querier, ws, customer uuid.UUID) (bool, error) {
	ids, err := uuidsOf(ctx, q, sqlCustKeyShare, ws, customer)
	return len(ids) == 1, err
}

func (PgStore) DistinctCustomers(ctx context.Context, q db.Querier, ws uuid.UUID, ids []uuid.UUID) (n int, err error) {
	return n, q.QueryRow(ctx, sqlDistinctCustomers, ws, ids).Scan(&n)
}
