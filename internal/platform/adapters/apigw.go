package adapters

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
)

// APIGWRequest is the payload format 2.0 of an API Gateway HTTP API and of a Lambda Function URL (the two are the same JSON). Own type,
// no third-party proxy library. Cookies are not read (F00 8.11); the API authenticates by bearer credential.
type APIGWRequest struct {
	Version        string            `json:"version"`
	RouteKey       string            `json:"routeKey"`
	RawPath        string            `json:"rawPath"`
	RawQueryString string            `json:"rawQueryString"`
	Cookies        []string          `json:"cookies,omitempty"`
	Headers        map[string]string `json:"headers"`
	Body           string            `json:"body"`
	IsBase64       bool              `json:"isBase64Encoded"`
	RequestContext struct {
		DomainName string `json:"domainName"`
		HTTP       struct {
			Method   string `json:"method"`
			Path     string `json:"path"`
			Protocol string `json:"protocol"`
			SourceIP string `json:"sourceIp"`
		} `json:"http"`
	} `json:"requestContext"`
}

var ErrBadRequest = errors.New("adapters: invalid API Gateway request")

// IsFunctionURL reports a request that arrived through a Lambda Function URL (its domain is <id>.lambda-url.<region>.on.aws).
func (r APIGWRequest) IsFunctionURL() bool {
	return strings.Contains(r.RequestContext.DomainName, ".lambda-url.")
}

// ToHTTP converts the event to an *http.Request bound to ctx. The peer address and X-Forwarded-For are the gateway's sourceIp: a value
// the client sent in X-Forwarded-For is dropped, because only the gateway's own address is trustworthy. Hop headers a client could use
// to spoof the scheme or host are replaced.
func (r APIGWRequest) ToHTTP(ctx context.Context) (*http.Request, error) {
	method := r.RequestContext.HTTP.Method
	if method == "" || !strings.HasPrefix(r.RawPath, "/") {
		return nil, fmt.Errorf("%w: method or path missing", ErrBadRequest)
	}
	body := []byte(r.Body)
	if r.IsBase64 {
		var err error
		if body, err = base64.StdEncoding.DecodeString(r.Body); err != nil {
			return nil, fmt.Errorf("%w: body is not base64", ErrBadRequest)
		}
	}
	u := url.URL{Path: r.RawPath, RawQuery: r.RawQueryString}
	if p, err := url.PathUnescape(r.RawPath); err == nil {
		u.Path, u.RawPath = p, r.RawPath
	}
	var rd io.Reader = http.NoBody
	if len(body) > 0 {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), rd)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrBadRequest, err)
	}
	for k, v := range r.Headers {
		req.Header.Set(k, v)
	}
	req.Host = req.Header.Get("Host")
	if req.Host == "" {
		req.Host = r.RequestContext.DomainName
	}
	req.Header.Del("Host")
	req.Header.Del("X-Forwarded-Host")
	req.Header.Set("X-Forwarded-Proto", "https")
	if ip := net.ParseIP(r.RequestContext.HTTP.SourceIP); ip != nil {
		req.Header.Set("X-Forwarded-For", ip.String())
		req.RemoteAddr = net.JoinHostPort(ip.String(), "0")
	} else {
		req.Header.Del("X-Forwarded-For")
	}
	req.ContentLength = int64(len(body))
	return req, nil
}
