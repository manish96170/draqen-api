package safehttp

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

func readAll(t *testing.T, r *rig) ([]byte, error) {
	t.Helper()
	resp, err := r.get(t, "https://example.com/")
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	return io.ReadAll(resp.Body)
}

func sized(n int) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(bytes.Repeat([]byte("a"), n))
	})
}

func TestResponseCapBoundary(t *testing.T) {
	b, err := readAll(t, newRig(t, sized(MaxResponseBytes), nil))
	if err != nil || len(b) != MaxResponseBytes {
		t.Fatalf("exact cap: %d bytes, %v", len(b), err)
	}
	if _, err = readAll(t, newRig(t, sized(MaxResponseBytes+1), nil)); !errors.Is(err, ErrResponseTooLarge) {
		t.Fatalf("cap+1 = %v, want ErrResponseTooLarge", err)
	}
}

func TestResponseCapRefusesDeclaredLengthEarly(t *testing.T) {
	r := newRig(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(MaxResponseBytes+1))
		w.WriteHeader(200)
	}), nil)
	if _, err := r.get(t, "https://example.com/"); !errors.Is(err, ErrResponseTooLarge) {
		t.Fatalf("got %v, want ErrResponseTooLarge before the body is read", err)
	}
}

func TestGzipResponseIsRefusedNotDecoded(t *testing.T) {
	r := newRig(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		zw := gzip.NewWriter(w)
		_, _ = zw.Write([]byte(strings.Repeat("a", 4*MaxResponseBytes)))
		_ = zw.Close()
	}), nil)
	if _, err := readAll(t, r); !errors.Is(err, ErrEncoding) {
		t.Fatalf("gzip bomb = %v, want ErrEncoding (nothing is decoded behind the cap)", err)
	}
}

func TestLimitBodyStopsReading(t *testing.T) {
	src := io.NopCloser(strings.NewReader(strings.Repeat("x", 100)))
	lb := limitBody(src, 10)
	var b []byte
	var err error
	buf := make([]byte, 64)
	for i := 0; i < 50 && err == nil; i++ {
		var n int
		n, err = lb.Read(buf)
		b = append(b, buf[:n]...)
	}
	if len(b) != 10 || !errors.Is(err, ErrResponseTooLarge) {
		t.Fatalf("read %d bytes, %v", len(b), err)
	}
	if _, err = lb.Read(make([]byte, 1)); !errors.Is(err, ErrResponseTooLarge) {
		t.Fatalf("sticky error = %v", err)
	}
}
