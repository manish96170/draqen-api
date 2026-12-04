package safehttp

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
)

// prepare clones the request and drops any caller Accept-Encoding, so the transport negotiates gzip itself and decodes it
// before the size cap sees the bytes. A response that still names a Content-Encoding is refused in Do.
func prepare(req *http.Request) *http.Request {
	r := req.Clone(req.Context())
	r.Header.Del("Accept-Encoding")
	return r
}

// encoded reports a response that names any coding other than identity in any Content-Encoding field value (the
// transport removes the header when it decoded gzip itself, so a remaining coding is one nobody decoded).
func encoded(h http.Header) bool {
	for _, v := range h.Values("Content-Encoding") {
		for _, c := range strings.Split(v, ",") {
			if c = strings.TrimSpace(c); c != "" && !strings.EqualFold(c, "identity") {
				return true
			}
		}
	}
	return false
}

// hasBody reports whether a response to method with status can carry a body (so its declared length matters).
func hasBody(method string, status int) bool {
	return method != http.MethodHead && status >= 200 && status != http.StatusNoContent && status != http.StatusNotModified
}

// failed turns a transport error into a sanitised one and settles the breaker admission.
func (c *Client) failed(ctx context.Context, tk ticket, err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	switch {
	case errors.Is(err, ErrHostBlocked), errors.Is(err, ErrTooManyRedirects), errors.Is(err, ErrRetryAfter):
		c.br.skip(tk)
		return err
	case errors.Is(err, ErrTLSFailed):
		c.br.record(tk, false)
		return err
	case ctx.Err() != nil:
		c.br.skip(tk)
		return ctx.Err()
	}
	c.br.record(tk, false)
	if errors.Is(err, ErrTransport) {
		return err
	}
	return transport(failReason(err))
}
