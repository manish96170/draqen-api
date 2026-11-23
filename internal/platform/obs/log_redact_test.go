package obs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

func TestLoggerRedactsEveryPath(t *testing.T) {
	const marker = "MARKER-SECRET-VALUE-123"
	type nested struct {
		Token string
		Inner map[string]any
		List  []any
	}
	var nilErr *strings.Builder
	cases := map[string]func(*slog.Logger){
		"msg":      func(l *slog.Logger) { l.Info("failed " + "password=" + marker) },
		"attr key": func(l *slog.Logger) { l.Info("m", "api_key", marker, "Authorization", "Bearer "+marker) },
		"attr str": func(l *slog.Logger) {
			l.Info("m", "url", "postgres://user:"+marker+"@db.internal/app?sslmode=disable&password="+marker)
		},
		"nested": func(l *slog.Logger) {
			l.Info("m", "req", nested{Token: marker, Inner: map[string]any{"password": marker, "ok": []string{"token=" + marker}}, List: []any{map[string]string{"secret": marker}}})
		},
		"ptr": func(l *slog.Logger) { l.Info("m", "req", &nested{Token: marker}) },
		"chain": func(l *slog.Logger) {
			l.Error("m", "err", fmt.Errorf("outer: %w", errors.New("dial https://bob:"+marker+"@h/x?token="+marker)))
		},
		"panic":    func(l *slog.Logger) { l.Error("m", "panic", any(fmt.Errorf("secret=%s", marker))) },
		"panicstr": func(l *slog.Logger) { l.Error("m", "panic", any("token: "+marker)) },
		"group":    func(l *slog.Logger) { l.Info("m", slog.Group("g", "password", marker)) },
		"withattr": func(l *slog.Logger) { l.With("secret", marker).Info("m") },
		"bytes":    func(l *slog.Logger) { l.Info("m", "raw", []byte(marker)) },
		"payload":  func(l *slog.Logger) { l.Info("m", "payload", map[string]any{"a": marker}, "body", marker) },
		"query":    func(l *slog.Logger) { l.Info("m", "path", "/cb?code="+marker+"&state=x") },
		"jwt":      func(l *slog.Logger) { l.Info("m", "x", "eyJhbGciOi.eyJzdWIiOiIxIn0.sig"+marker) },
		"stringer": func(l *slog.Logger) { l.Info("m", "e", badStringer{marker}) },
		"nilptr":   func(l *slog.Logger) { l.Info("m", "e", nilErr) },
	}
	for name, f := range cases {
		c, b := newTestCore(Full)
		f(c.Logger(context.Background()))
		if b.Len() == 0 {
			t.Errorf("%s: nothing logged", name)
		}
		if strings.Contains(b.String(), marker) {
			t.Errorf("%s: marker leaked: %s", name, b.String())
		}
	}
}

func TestLoggerHashesEmails(t *testing.T) {
	c, b := newTestCore(Standard)
	c.Logger(context.Background()).Info("sent to Ann.Lee@Example.com", "email", "ann@example.com", "to_email", "ann%40example.com", "n", 1)
	out := b.String()
	if strings.Contains(strings.ToLower(out), "example.com") || strings.Count(out, "email:") != 3 {
		t.Fatalf("emails not hashed: %s", out)
	}
	if HashEmail("ANN@example.com") != HashEmail("ann@example.com") {
		t.Fatal("hash must ignore case")
	}
}
