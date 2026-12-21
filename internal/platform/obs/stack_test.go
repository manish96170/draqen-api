package obs

import (
	"bytes"
	"log/slog"
	"runtime"
	"strings"
	"testing"
)

func synthFrames() []runtime.Frame {
	return []runtime.Frame{
		{Function: repoModule + "internal/issues.(*Service).Create", File: "/home/dev/src/repo/internal/issues/service_create.go", Line: 41},
		{Function: "runtime.gopanic", File: "/usr/local/go/src/runtime/panic.go", Line: 7},
		{Function: "github.com/jackc/pgx/v5.(*Conn).Exec", File: "/home/dev/pkg/mod/github.com/jackc/pgx/v5@v5.7.0/conn.go", Line: 9},
		{Function: repoModule + "cmd/api.main", File: `C:\src\repo\cmd\api\main.go`, Line: 3},
		{Function: "testing.tRunner", File: "/usr/local/go/src/testing/testing.go", Line: 1},
	}
}

func stackAttr() slog.Attr { return slog.Any(FieldStack, stackValue(sanitizeFrames(synthFrames()))) }

func TestSanitizeFrames(t *testing.T) {
	got := sanitizeFrames(synthFrames())
	want := "internal/issues.(*Service).Create service_create.go:41\ngithub.com/jackc/pgx/v5.(*Conn).Exec conn.go:9\ncmd/api.main main.go:3"
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	for _, bad := range []string{"/home", "/usr", "GOROOT", "C:", "pkg/mod", "\\"} {
		if strings.Contains(got, bad) {
			t.Errorf("leaks %q", bad)
		}
	}
}

func TestSanitizeFramesCaps(t *testing.T) {
	var many []runtime.Frame
	for i := 0; i < 40; i++ {
		many = append(many, runtime.Frame{Function: "x.F", File: "/a/b.go", Line: i})
	}
	if n := strings.Count(sanitizeFrames(many), "\n") + 1; n != 16 {
		t.Fatalf("frames %d", n)
	}
	long := []runtime.Frame{{Function: "p." + strings.Repeat("F", 1500), File: "a.go"}, {Function: "p." + strings.Repeat("G", 1500), File: "b.go"}}
	if s := sanitizeFrames(long); len(s) > 2048 || strings.Contains(s, "GGG") {
		t.Fatalf("byte cap: %d", len(s))
	}
}

func TestSanitizeFramesControlChars(t *testing.T) {
	s := sanitizeFrames([]runtime.Frame{{Function: "p.F\ninjected\x00 line\r", File: "/x/a\nb.go", Line: 1}})
	if strings.ContainsAny(s, "\r\x00") || strings.Count(s, "\n") != 0 || !strings.HasSuffix(s, ":1") {
		t.Fatalf("%q", s)
	}
}

func TestStackAttrRealFramesNoAbsolutePath(t *testing.T) {
	s := StackAttr(0).Value.Any().(stackValue)
	if !strings.Contains(string(s), "TestStackAttrRealFramesNoAbsolutePath stack_test.go:") || strings.Contains(string(s), "/") && strings.Contains(strings.SplitN(string(s), " ", 2)[1], "/") {
		t.Fatalf("%q", s)
	}
	if strings.Contains(string(s), "/"+"usr"+"/local/go") {
		t.Fatal("GOROOT leaked")
	}
}

func TestStackOnlyAtError(t *testing.T) {
	for _, tc := range []struct {
		lvl  slog.Level
		want bool
	}{{slog.LevelInfo, false}, {slog.LevelWarn, false}, {slog.LevelError, true}} {
		var b bytes.Buffer
		l := newObs(t, &b, WithLevel(Full)).Logger(testCtx())
		l.Log(testCtx(), tc.lvl, "m", stackAttr())
		l.With(stackAttr()).Log(testCtx(), tc.lvl, "m")
		if got := strings.Contains(b.String(), `"stack"`); got != tc.want {
			t.Errorf("%v: stack present=%v", tc.lvl, got)
		}
	}
	var b bytes.Buffer
	newObs(t, &b, WithLevel(Full)).Logger(testCtx()).Error("m", FieldStack, "caller text /home/x")
	if strings.Contains(b.String(), "caller text") {
		t.Fatalf("plain string stack kept: %s", b.String())
	}
}
