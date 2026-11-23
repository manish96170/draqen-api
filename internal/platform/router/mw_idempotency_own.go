package router

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/idempotency"
)

// own runs the handler as the owner of the claim and settles it: 5xx, a canceled request or a panic Release it (a panic is re-raised to
// the recover middleware), everything else is recorded according to the route mode. A failure to record is logged by code only: the
// mutation already happened, so the response is still returned.
func (m *idem) own(ctx context.Context, r *Request, rt IdemRoute, c *IdempotencyClaim, next Handler) (*Response, error) {
	settled := false
	defer func() {
		if !settled {
			m.settle(ctx, r, c, func(sc context.Context) error { return m.st.Release(sc, c.h.Claim) })
		}
	}()
	hctx := context.WithValue(ctx, idemKey{}, c)
	if f, ok := idempotency.FenceOf(m.st, c.h.Claim); ok {
		hctx = db.WithTxFence(hctx, f)
	}
	resp, err := next(hctx, r)
	resp = settle(m.d, r, resp, err)
	settled = true
	if resp.Status >= http.StatusInternalServerError || ctx.Err() != nil {
		m.settle(ctx, r, c, func(sc context.Context) error { return m.st.Release(sc, c.h.Claim) })
		return resp, nil
	}
	m.settle(ctx, r, c, func(sc context.Context) error { return m.finish(sc, rt, c, resp) })
	return resp, nil
}

func (m *idem) finish(ctx context.Context, rt IdemRoute, c *IdempotencyClaim, resp *Response) error {
	cl, ok := c.h.Claim, resp.Stream == nil
	hdr := func(k string) string { return resp.Headers.Get(k) }
	ref, grp, sync := c.recorded()
	if sync == 0 {
		sync, _ = strconv.ParseInt(hdr(syncHeader), 10, 64)
	}
	st := idempotency.Stored{Status: resp.Status, Body: resp.Raw, ETag: hdr("ETag"), LastSyncID: sync, ChangeGroupID: grp, ResourceRef: ref,
		Headers: map[string]string{}}
	for _, k := range []string{"ETag", "Location", syncHeader} {
		if v := hdr(k); v != "" {
			st.Headers[k] = v
		}
	}
	if resp.ContentType != "" {
		st.Headers["Content-Type"] = resp.ContentType
	}
	clientErr := resp.Status >= 400 && resp.Status < 500
	switch {
	case ok && (rt.Mode == IdemStoreBody || (rt.Mode == IdemReference && clientErr)):
		return m.st.Complete(ctx, cl, st)
	case rt.Mode == IdemReference && ok && resp.Status >= 200 && resp.Status < 300 && ref != uuid.Nil:
		return m.st.Complete(ctx, cl, idempotency.Stored{Status: resp.Status, ResourceRef: ref, LastSyncID: sync, ChangeGroupID: grp, ETag: hdr("ETag")})
	}
	return m.st.Withhold(ctx, cl, resp.Status)
}

func (m *idem) settle(ctx context.Context, r *Request, c *IdempotencyClaim, f func(context.Context) error) {
	sc, cancel := context.WithTimeout(context.WithoutCancel(ctx), storeTimeout)
	defer cancel()
	if err := f(sc); err != nil {
		code := "store_error"
		if errors.Is(err, idempotency.ErrClaimLost) {
			code = "claim_lost"
		}
		m.d.log().ErrorContext(ctx, "router: idempotency settle failed", "request_id", r.Meta.RequestID, "operation", r.Route.OperationID, "error_code", code)
	}
}
