package boot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

// Invoke handles one Lambda invocation payload.
type Invoke func(ctx context.Context, payload []byte) ([]byte, error)

// Typed adapts a typed handler (the adapters of U15) to Invoke: the payload is decoded into E and the result encoded as JSON.
func Typed[E, R any](h func(context.Context, E) (R, error)) Invoke {
	return func(ctx context.Context, payload []byte) ([]byte, error) {
		var ev E
		if err := json.Unmarshal(payload, &ev); err != nil {
			return nil, fmt.Errorf("boot: the event is not valid JSON for this function: %w", err)
		}
		res, err := h(ctx, ev)
		if err != nil {
			return nil, err
		}
		return json.Marshal(res)
	}
}

// TypedErr is Typed for a handler that returns no result (the scheduler tick): success answers null.
func TypedErr[E any](h func(context.Context, E) error) Invoke {
	return Typed(func(ctx context.Context, e E) (any, error) { return nil, h(ctx, e) })
}

// RunLambda is the Lambda Runtime API loop (own client: the binary does not carry aws-lambda-go). It fetches an invocation, runs h under a
// context that ends at the invocation deadline, and posts the result or the error, until ctx ends. A panic of h is an invocation error,
// never a dead process. api is AWS_LAMBDA_RUNTIME_API (host:port).
func RunLambda(ctx context.Context, api string, hc *http.Client, h Invoke) error {
	base := "http://" + api + "/2018-06-01/runtime/"
	for ctx.Err() == nil {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"invocation/next", nil)
		if err != nil {
			return err
		}
		resp, err := hc.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("boot: runtime API next: %w", err)
		}
		payload, rerr := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if ctx.Err() != nil {
			return nil
		}
		if rerr != nil || resp.StatusCode != http.StatusOK {
			return fmt.Errorf("boot: runtime API next: status %d", resp.StatusCode)
		}
		id := resp.Header.Get("Lambda-Runtime-Aws-Request-Id")
		out, herr := invoke(ctx, h, payload, resp.Header.Get("Lambda-Runtime-Deadline-Ms"))
		if herr != nil {
			err = post(ctx, hc, base+"invocation/"+id+"/error", errorBody(herr))
		} else {
			err = post(ctx, hc, base+"invocation/"+id+"/response", out)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func invoke(ctx context.Context, h Invoke, payload []byte, deadlineMs string) (out []byte, err error) {
	if ms, perr := strconv.ParseInt(deadlineMs, 10, 64); perr == nil && ms > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, time.UnixMilli(ms))
		defer cancel()
	}
	defer func() {
		if r := recover(); r != nil {
			out, err = nil, fmt.Errorf("handler panicked: %v", r)
		}
	}()
	return h(ctx, payload)
}

// InitError reports a failed initialisation to the Runtime API so the platform records an init failure instead of a silent timeout.
func InitError(ctx context.Context, api string, hc *http.Client, cause error) error {
	return post(ctx, hc, "http://"+api+"/2018-06-01/runtime/init/error", errorBody(cause))
}

func errorBody(err error) []byte {
	b, _ := json.Marshal(map[string]string{"errorMessage": err.Error(), "errorType": "Error"})
	return b
}

func post(ctx context.Context, hc *http.Client, url string, body []byte) error {
	req, err := http.NewRequestWithContext(context.WithoutCancel(ctx), http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	resp, err := hc.Do(req)
	if err != nil {
		return errors.New("boot: runtime API post failed")
	}
	_ = resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("boot: runtime API post: status %d", resp.StatusCode)
	}
	return nil
}
