package libretranslate

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
)

const snippetBytes = 4 << 10

// do sends one JSON request and decodes a 2xx answer into out. in is nil for GET.
func (a *Adapter) do(ctx context.Context, method, path string, in, out any) error {
	ctx, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return &Error{Class: errBadResponse}
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, a.base+path, body)
	if err != nil {
		return &Error{Class: errBadResponse}
	}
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
	if len(raw) > maxBodyBytes {
		return &Error{Class: errBadResponse}
	}
	return decode(raw, out)
}

func decode(raw []byte, out any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if err := dec.Decode(out); err != nil || dec.More() {
		return &Error{Class: errBadResponse}
	}
	return nil
}
