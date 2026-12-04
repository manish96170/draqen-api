package safehttp

import "io"

// MaxResponseBytes is the response cap (2 MiB), applied to the decoded body.
const MaxResponseBytes = 2 << 20

type limited struct {
	rc   io.ReadCloser
	left int64
	err  error
}

func limitBody(rc io.ReadCloser, max int64) io.ReadCloser { return &limited{rc: rc, left: max} }

func (l *limited) Read(p []byte) (int, error) {
	if l.err != nil {
		return 0, l.err
	}
	if int64(len(p)) > l.left+1 {
		p = p[:l.left+1]
	}
	n, err := l.rc.Read(p)
	if int64(n) > l.left {
		n, l.err = int(l.left), ErrResponseTooLarge
		l.left = 0
		return n, l.err
	}
	l.left -= int64(n)
	if err != nil && err != io.EOF {
		err = bodyError(err)
		l.err = err
	}
	return n, err
}

func (l *limited) Close() error {
	if err := l.rc.Close(); err != nil {
		return bodyError(err)
	}
	return nil
}

// bodyError reduces a body read or close failure to a fixed reason: socket addresses never reach the caller.
func bodyError(err error) error {
	if r := failReason(err); r != "connect" {
		return transport(r)
	}
	return transport("read")
}
