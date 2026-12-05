package boot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"

	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
)

// InitError logs a failed initialisation and, when the process runs in Lambda (API set), posts it to the Runtime API so the platform records
// an init failure instead of a silent timeout. Only the class, the safe detail and the correlation id are sent.
func (rt Runtime) InitError(ctx context.Context, msg string, cause error) {
	f := Report(rt.Out, msg, cause)
	if rt.API != "" {
		_ = rt.post(ctx, "http://"+rt.API+"/2018-06-01/runtime/init/error", errorBody(f))
	}
}

// FailStart reports a start failure that happens before the App exists (configuration, role) and returns the exit code: in Lambda the
// failure also goes to /init/error. getenv names AWS_LAMBDA_RUNTIME_API.
func FailStart(ctx context.Context, in Inputs, hc *http.Client, msg string, err error) int {
	lookup := in.Lookup
	if lookup == nil {
		lookup = os.LookupEnv
	}
	api, _ := lookup("AWS_LAMBDA_RUNTIME_API")
	Runtime{API: api, Client: hc, Out: in.Out}.InitError(ctx, msg, err)
	return 2
}

// StartPlan is NewPlan for a main: a failure is reported (and posted to /init/error in Lambda) and the exit code is returned with a nil plan.
func StartPlan(ctx context.Context, in Inputs, p bootstrap.Profile, name string, hc *http.Client) (*Plan, int) {
	pl, err := NewPlan(in, p)
	if err != nil {
		return nil, FailStart(ctx, in, hc, name+": invalid configuration", err)
	}
	return pl, 0
}

func errorBody(f Failure) []byte {
	b, _ := json.Marshal(map[string]string{"errorMessage": f.Detail + " (correlation id " + f.ID + ")", "errorType": f.Class})
	return b
}

func (rt Runtime) post(ctx context.Context, url string, body []byte) error {
	d := rt.PostTimeout
	if d <= 0 {
		d = PostTimeout
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), d)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	resp, err := rt.Client.Do(req)
	if err != nil {
		return errors.New("boot: runtime API post failed")
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode >= 300 {
		return fmt.Errorf("boot: runtime API post: status %d", resp.StatusCode)
	}
	return nil
}
