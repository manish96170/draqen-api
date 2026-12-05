package devtool

import (
	"context"
	"fmt"
	"net/http"
	"time"
)

// waitHealth polls url until it answers 200 or ctx ends. It reports the last failure on timeout.
func (e Env) waitHealth(ctx context.Context, url string) error { return e.waitHTTP(ctx, url, false) }

// waitHTTP is waitHealth; anyStatus accepts any HTTP answer (the server is reachable) instead of only 200.
func (e Env) waitHTTP(ctx context.Context, url string, anyStatus bool) error {
	var last error
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
		if err != nil {
			return err
		}
		resp, err := e.Client.Do(req)
		if err == nil {
			_ = resp.Body.Close()
			if anyStatus || resp.StatusCode == http.StatusOK {
				return nil
			}
			err = fmt.Errorf("status %d", resp.StatusCode)
		}
		last = err
		select {
		case <-ctx.Done():
			return fmt.Errorf("GET %s did not answer 200: %w", url, last)
		case <-tick.C:
		}
	}
}
