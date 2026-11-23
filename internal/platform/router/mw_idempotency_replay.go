package router

import (
	"context"
	"net/http"
	"strconv"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/idempotency"
)

const syncHeader = "Draqen-Sync-Id"

// storedHeaders is the allow-list of response headers a stored answer may keep (never Set-Cookie or anything else a handler adds).
var storedHeaders = []string{"Content-Type", "ETag", "Location", syncHeader}

func (m *idem) replay(ctx context.Context, r *Request, rt IdemRoute, st idempotency.Stored) (*Response, error) {
	var resp *Response
	switch rt.Mode {
	case IdemStoreBody:
		if err := rt.Authorize(ctx, r); err != nil {
			return nil, err
		}
		resp = storedResponse(st)
	case IdemReference:
		if st.Status >= 400 && st.Status < 500 {
			resp = storedResponse(st)
			break
		}
		got, err := rt.Reread(ctx, r, st)
		if err != nil {
			return nil, err
		}
		if got == nil {
			return nil, apperr.New(apperr.CodeInternal, "")
		}
		c := *got
		c.Headers = got.Headers.Clone()
		if c.Headers == nil {
			c.Headers = http.Header{}
		}
		if st.Status >= 200 && st.Status < 300 && c.Status >= 200 && c.Status < 300 {
			c.Status = st.Status
		}
		if st.LastSyncID > 0 {
			c.Headers.Set(syncHeader, strconv.FormatInt(st.LastSyncID, 10))
		}
		resp = &c
	default:
		return nil, apperr.New(apperr.CodeReplayUnavailable, "")
	}
	resp.Headers.Set(replayHeader, "true")
	return resp, nil
}

func storedResponse(st idempotency.Stored) *Response {
	resp := &Response{Status: st.Status, Raw: st.Body, Headers: http.Header{}, ContentType: st.Headers["Content-Type"]}
	for _, k := range storedHeaders[1:] {
		if v := st.Headers[k]; v != "" {
			resp.Headers.Set(k, v)
		}
	}
	if resp.Raw == nil {
		resp.Raw = []byte{}
	}
	return resp
}
