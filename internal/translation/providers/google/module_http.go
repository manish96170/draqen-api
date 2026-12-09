package google

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/manish96170/draqen-api/internal/translation/providers"
)

const snippetBytes = 4 << 10

// do sends one JSON request with the bearer token and decodes a 2xx answer into out. in is nil for GET.
func (a *Adapter) do(ctx context.Context, method, path string, in, out any) error {
	ctx, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()
	tok, err := a.bearer(ctx)
	if err != nil {
		return err
	}
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return &Error{Class: errBadResponse}
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, baseURL+path, body)
	if err != nil {
		return &Error{Class: errBadResponse}
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "draqen-translation")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := a.doer.Do(req)
	if err != nil {
		return a.transportError(ctx, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		snip, _ := io.ReadAll(io.LimitReader(resp.Body, snippetBytes))
		return statusError(resp.StatusCode, resp.Header, snip, a.clk.Now())
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil {
		return a.transportError(ctx, err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if len(raw) > maxBodyBytes || dec.Decode(out) != nil || dec.More() {
		return &Error{Class: errBadResponse}
	}
	return nil
}

// bearer resolves the token and refuses anything that is not printable ASCII (header injection).
func (a *Adapter) bearer(ctx context.Context) (string, error) {
	t, err := a.token(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("google: %w", ctx.Err())
		}
		return "", &Error{Class: providers.ErrAuth}
	}
	if t == "" {
		return "", &Error{Class: providers.ErrAuth}
	}
	for i := 0; i < len(t); i++ {
		if t[i] <= ' ' || t[i] >= 0x7f {
			return "", &Error{Class: providers.ErrAuth}
		}
	}
	return t, nil
}
