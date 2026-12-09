package localfs

import (
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

// Handler serves the signed URLs: GET and HEAD of PresignGet, PUT of PresignUpload. Mount it at the path of Config.BaseURL with the
// prefix stripped (the request path is then "/<token>"). Responses carry no detail beyond the status code.
func (s *Store) Handler() http.Handler { return http.HandlerFunc(s.serve) }

func (s *Store) serve(w http.ResponseWriter, r *http.Request) {
	tok := strings.TrimPrefix(r.URL.Path, "/")
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		s.serveGet(w, r, tok)
	case http.MethodPut:
		s.servePut(w, r, tok)
	default:
		w.Header().Set("Allow", "GET, HEAD, PUT")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Store) serveGet(w http.ResponseWriter, r *http.Request, tok string) {
	c, err := s.verify(tok, opGet)
	if err != nil {
		fail(w, err)
		return
	}
	rc, info, err := s.reader(r.Context(), objectstore.Bucket(c.Bucket), c.Key, objectstore.GetOpts{})
	if err != nil {
		fail(w, err)
		return
	}
	defer func() { _ = rc.Close() }()
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Disposition", "attachment")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "sandbox")
	h.Set("Cache-Control", "private, no-store")
	h.Set("ETag", `"`+info.ETag+`"`)
	h.Set("Content-Length", strconv.FormatInt(info.Size, 10))
	if r.Method == http.MethodGet {
		_, _ = io.Copy(w, rc)
	}
}

func (s *Store) servePut(w http.ResponseWriter, r *http.Request, tok string) {
	c, err := s.verify(tok, opPut)
	if err != nil {
		fail(w, err)
		return
	}
	if c.CT != "" && r.Header.Get("Content-Type") != c.CT {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	q := putReq{b: objectstore.Bucket(c.Bucket), key: c.Key, r: r.Body, o: objectstore.PutOpts{ContentType: c.CT, IfNoneMatch: c.NX},
		max: min(c.Max, s.cfg.MaxPutBytes), wantSHA: c.SHA}
	if _, err := s.ingest(r.Context(), q); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func fail(w http.ResponseWriter, err error) {
	code := map[ports.Kind]int{ports.KindDenied: http.StatusForbidden, ports.KindNotFound: http.StatusNotFound, ports.KindInvalid: http.StatusBadRequest,
		ports.KindLimit: http.StatusRequestEntityTooLarge, ports.KindConflict: http.StatusConflict, ports.KindTimeout: http.StatusRequestTimeout}[ports.KindOf(err)]
	if code == 0 {
		code = http.StatusInternalServerError
	}
	http.Error(w, http.StatusText(code), code)
}
