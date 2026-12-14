package obs

import (
	"bytes"
	"log/slog"
	"strings"
	"sync"
	"testing"
)

func countKey(out, key string) int { return strings.Count(out, `"`+key+`":`) }

func stackLogger(t *testing.T) (*slog.Logger, *bytes.Buffer) {
	var b bytes.Buffer
	return newObs(t, &b, WithLevel(Full)).Logger(testCtx()), &b
}

func TestStackAcrossHandlerPaths(t *testing.T) {
	const marker = "service_create.go:41"
	cases := []struct {
		name string
		lvl  slog.Level
		emit func(l *slog.Logger, lvl slog.Level)
		want bool
	}{
		{"with error", slog.LevelError, func(l *slog.Logger, v slog.Level) { l.With(stackAttr()).Log(testCtx(), v, "m") }, true},
		{"with info", slog.LevelInfo, func(l *slog.Logger, v slog.Level) { l.With(stackAttr()).Log(testCtx(), v, "m") }, false},
		{"with warn", slog.LevelWarn, func(l *slog.Logger, v slog.Level) { l.With(stackAttr()).Log(testCtx(), v, "m") }, false},
		{"with group error", slog.LevelError, func(l *slog.Logger, v slog.Level) { l.With(stackAttr()).WithGroup("g").Log(testCtx(), v, "m", "n", 1) }, true},
		{"group with error", slog.LevelError, func(l *slog.Logger, v slog.Level) { l.WithGroup("g").With(stackAttr()).Log(testCtx(), v, "m") }, true},
		{"group with info", slog.LevelInfo, func(l *slog.Logger, v slog.Level) { l.WithGroup("g").With(stackAttr()).Log(testCtx(), v, "m") }, false},
		{"record group info", slog.LevelInfo, func(l *slog.Logger, v slog.Level) { l.Log(testCtx(), v, "m", slog.Group("g", stackAttr())) }, false},
		{"nested group info", slog.LevelInfo, func(l *slog.Logger, v slog.Level) {
			l.Log(testCtx(), v, "m", slog.Group("a", slog.Group("b", stackAttr())))
		}, false},
		{"nested group error", slog.LevelError, func(l *slog.Logger, v slog.Level) {
			l.Log(testCtx(), v, "m", slog.Group("a", slog.Group("b", stackAttr())))
		}, true},
		{"fatal", slog.LevelError + 4, func(l *slog.Logger, v slog.Level) { l.With(stackAttr()).Log(testCtx(), v, "m") }, true},
	}
	for _, c := range cases {
		l, b := stackLogger(t)
		c.emit(l, c.lvl)
		got := strings.Contains(b.String(), marker)
		if n := countKey(b.String(), "stack"); n > 1 {
			t.Errorf("%s: %d stack keys", c.name, n)
		}
		if got != c.want {
			t.Errorf("%s: stack present=%v: %s", c.name, got, b.String())
		}
		if !c.want && (strings.Contains(b.String(), `"stack"`) || strings.Contains(b.String(), `"g":`) || strings.Contains(b.String(), `"a":`)) {
			t.Errorf("%s: residue: %s", c.name, b.String())
		}
	}
}

func TestStackGroupPlacement(t *testing.T) {
	l, b := stackLogger(t)
	l.With(stackAttr()).WithGroup("g").Error("m", "n", 1)
	if !strings.Contains(b.String(), `"stack":"internal/issues`) || !strings.Contains(b.String(), `"g":{"n":1}`) {
		t.Fatalf("%s", b.String())
	}
	b.Reset()
	l.WithGroup("g").Error("m", slog.Group("h", stackAttr()))
	if !strings.Contains(b.String(), `"g":{"h":{"stack":"internal/issues`) {
		t.Fatalf("%s", b.String())
	}
}

func TestStackDerivedLoggerImmutableAndConcurrent(t *testing.T) {
	l, b := stackLogger(t)
	d := l.With(stackAttr())
	l.Error("plain")
	if strings.Contains(b.String(), `"stack"`) {
		t.Fatalf("original logger gained a stack: %s", b.String())
	}
	b.Reset()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			d.Error("e")
			d.Info("i")
			d.WithGroup("g").Warn("w")
		}()
	}
	wg.Wait()
	if n := strings.Count(b.String(), `"stack"`); n != 8 {
		t.Fatalf("stack lines %d, want 8", n)
	}
}

func TestOneStackPerRecord(t *testing.T) {
	s2 := slog.Any(FieldStack, stackValue("other.F x.go:2"))
	l, b := stackLogger(t)
	l.With(stackAttr()).With(stackAttr()).Error("x")
	l.With(stackAttr()).With(stackAttr()).With(stackAttr()).Error("x")
	if countKey(b.String(), "stack") != 2 {
		t.Fatalf("chained With: %s", b.String())
	}
	b.Reset()
	l.With(s2).Error("x", stackAttr())
	if countKey(b.String(), "stack") != 1 || !strings.Contains(b.String(), "service_create.go:41") || strings.Contains(b.String(), "x.go:2") {
		t.Fatalf("record must win: %s", b.String())
	}
	b.Reset()
	l.With(stackAttr()).With(s2).Error("x")
	if countKey(b.String(), "stack") != 1 || !strings.Contains(b.String(), "x.go:2") {
		t.Fatalf("latest With must win: %s", b.String())
	}
	b.Reset()
	l.Error("x", stackAttr(), s2)
	if countKey(b.String(), "stack") != 1 || !strings.Contains(b.String(), "x.go:2") || strings.Contains(b.String(), "service_create.go") {
		t.Fatalf("last in record must win: %s", b.String())
	}
	b.Reset()
	l.With(stackAttr()).WithGroup("g").Error("x", "n", 1)
	l.With(s2).WithGroup("g").With(stackAttr()).Error("x")
	if countKey(b.String(), "stack") != 2 {
		t.Fatalf("group With: %s", b.String())
	}
	b.Reset()
	l.WithGroup("g").With(stackAttr()).Error("x", s2)
	if countKey(b.String(), "stack") != 1 || !strings.Contains(b.String(), `"stack":"other.F`) {
		t.Fatalf("record root stack beats With under group: %s", b.String())
	}
}

func TestStackBoundedUnderChaining(t *testing.T) {
	l, b := stackLogger(t)
	l.Error("base")
	base := b.Len()
	b.Reset()
	d := l
	for i := 0; i < 50; i++ {
		d = d.With(stackAttr())
	}
	d.Error("base")
	if countKey(b.String(), "stack") != 1 || b.Len() > base+2048+64 {
		t.Fatalf("stacks %d size %d base %d", countKey(b.String(), "stack"), b.Len(), base)
	}
	b.Reset()
	l.Error("base")
	if strings.Contains(b.String(), `"stack"`) {
		t.Fatal("parent mutated")
	}
}
