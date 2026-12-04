package safehttp

import "net/http"

// checkRedirect allows at most 3 redirects, all https, all to the origin of the first request.
func (c *Client) checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) > maxRedirects {
		return ErrTooManyRedirects
	}
	host, err := checkURL(c.policy, req.URL, c.ports)
	if err != nil {
		return err
	}
	first, err := checkURL(c.policy, via[0].URL, c.ports)
	if err != nil || host != first || portOf(req.URL) != portOf(via[0].URL) {
		return blocked("redirect leaves the original host")
	}
	if r := req.Response; r != nil {
		c.rg.note(host, r.StatusCode, r.Header)
		if c.rg.check(host) != nil {
			// The request was already sent and may have had effect: hand the redirect response back instead of
			// following it or replaying the request. Calls to this host are gated until the wait has passed.
			return http.ErrUseLastResponse
		}
	}
	return nil
}
