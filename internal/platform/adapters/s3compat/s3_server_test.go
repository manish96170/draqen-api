package s3compat

import (
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
)

type s3obj struct {
	data  []byte
	hdr   http.Header
	until string
}

// s3Server is a small path-style S3 HTTP stand-in: it keeps objects in memory, honours If-None-Match, and records the headers of every
// request. fail, when set, answers every object request with that status and S3 error code.
type s3Server struct {
	mu       sync.Mutex
	objs     map[string]*s3obj
	reqs     []http.Header
	failCode int
	failName string
	lockOn   bool
	onPut    func(f *s3Server, key string) // runs inside a PUT before it is evaluated: a concurrent writer
}

// hasChecksum is the rule of real S3: a write with Object Lock parameters needs Content-MD5 or an x-amz-checksum-* header.
func hasChecksum(h http.Header) bool {
	for k := range h {
		if strings.HasPrefix(strings.ToLower(k), "x-amz-checksum-") && !strings.EqualFold(k, "X-Amz-Checksum-Algorithm") {
			return true
		}
	}
	return h.Get("Content-MD5") != ""
}

func (f *s3Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reqs = append(f.reqs, r.Header.Clone())
	path := strings.TrimPrefix(r.URL.Path, "/")
	bucket, key, _ := strings.Cut(path, "/")
	if f.failCode != 0 {
		s3Err(w, f.failCode, f.failName)
		return
	}
	switch {
	case key == "" && r.URL.Query().Has("object-lock"):
		state := "Disabled"
		if f.lockOn {
			state = "Enabled"
		}
		_, _ = fmt.Fprintf(w, `<ObjectLockConfiguration><ObjectLockEnabled>%s</ObjectLockEnabled></ObjectLockConfiguration>`, state)
	case key == "" && r.Method == http.MethodGet:
		f.list(w, r, bucket)
	case key == "":
		w.WriteHeader(http.StatusOK)
	default:
		f.object(w, r, bucket+"/"+key)
	}
}

func s3Err(w http.ResponseWriter, status int, code string) {
	w.WriteHeader(status)
	_ = xml.NewEncoder(w).Encode(struct {
		XMLName xml.Name `xml:"Error"`
		Code    string
		Message string
	}{Code: code, Message: "secret-message-must-not-surface"})
}

func (f *s3Server) object(w http.ResponseWriter, r *http.Request, k string) {
	o, ok := f.objs[k]
	switch r.Method {
	case http.MethodPut:
		body, _ := io.ReadAll(r.Body)
		if f.onPut != nil {
			f.onPut(f, k)
			_, ok = f.objs[k]
		}
		if r.Header.Get("X-Amz-Object-Lock-Mode") != "" && !hasChecksum(r.Header) {
			s3Err(w, http.StatusBadRequest, "InvalidRequest")
			return
		}
		if ok && r.Header.Get("If-None-Match") == "*" {
			s3Err(w, http.StatusPreconditionFailed, "PreconditionFailed")
			return
		}
		f.objs[k] = &s3obj{data: body, hdr: r.Header.Clone(), until: r.Header.Get("X-Amz-Object-Lock-Retain-Until-Date")}
		w.Header().Set("ETag", `"abc123"`)
		w.Header().Set("X-Amz-Version-Id", "v1")
	case http.MethodDelete:
		delete(f.objs, k)
		w.WriteHeader(http.StatusNoContent)
	case http.MethodGet, http.MethodHead:
		if !ok {
			s3Err(w, http.StatusNotFound, "NoSuchKey")
			return
		}
		data := o.data
		if rg := r.Header.Get("Range"); rg != "" {
			a, b, ok := parseRange(rg, len(data))
			if !ok {
				s3Err(w, http.StatusRequestedRangeNotSatisfiable, "InvalidRange")
				return
			}
			data = data[a : b+1]
			w.WriteHeader(http.StatusPartialContent)
		}
		w.Header().Set("ETag", `"abc123"`)
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		w.Header().Set("Content-Type", o.hdr.Get("Content-Type"))
		w.Header().Set("Last-Modified", "Mon, 07 Dec 2026 10:00:00 GMT")
		if o.until != "" {
			w.Header().Set("X-Amz-Object-Lock-Retain-Until-Date", o.until)
			w.Header().Set("X-Amz-Object-Lock-Mode", "COMPLIANCE")
		}
		if r.Method == http.MethodGet {
			_, _ = w.Write(data)
		}
	}
}

func (f *s3Server) list(w http.ResponseWriter, r *http.Request, bucket string) {
	q := r.URL.Query()
	max, _ := strconv.Atoi(q.Get("max-keys"))
	var keys []string
	for k := range f.objs {
		if rest, ok := strings.CutPrefix(k, bucket+"/"); ok && strings.HasPrefix(rest, q.Get("prefix")) && rest > q.Get("start-after") {
			keys = append(keys, rest)
		}
	}
	sort.Strings(keys)
	trunc := len(keys) > max
	if trunc {
		keys = keys[:max]
	}
	var sb strings.Builder
	for _, k := range keys {
		fmt.Fprintf(&sb, "<Contents><Key>%s</Key><Size>%d</Size><ETag>\"abc123\"</ETag></Contents>", k, len(f.objs[bucket+"/"+k].data))
	}
	_, _ = fmt.Fprintf(w, "<ListBucketResult><IsTruncated>%v</IsTruncated>%s</ListBucketResult>", trunc, sb.String())
}
