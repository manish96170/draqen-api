package obs

import (
	"log/slog"
	"path"
	"runtime"
	"strconv"
	"strings"
)

const (
	maxStackFrames = 16
	maxStackBytes  = 2048
	repoModule     = "github.com/manish96170/draqen-api/"
)

// stackValue is the only value the log policy lets through under the key "stack". Only StackAttr builds one, so the content has always
// passed sanitizeFrames; a plain string under "stack" is still omitted.
type stackValue string

// StackAttr is the F27 12.2 field "stack" (ERROR level only, sanitised): the caller supplies it with the error record, for example
// logger.Error("failed", obs.StackAttr(0)). skip 0 starts at the caller of StackAttr. The handler drops it from records below ERROR.
func StackAttr(skip int) slog.Attr {
	pcs := make([]uintptr, 64)
	n := runtime.Callers(skip+2, pcs)
	var fr []runtime.Frame
	it := runtime.CallersFrames(pcs[:n])
	for {
		f, more := it.Next()
		fr = append(fr, f)
		if !more {
			break
		}
	}
	return slog.Any(FieldStack, stackValue(sanitizeFrames(fr)))
}

// sanitizeFrames renders at most 16 frames as "<function> <file base>:<line>" lines, at most 2048 bytes. Functions lose this repo's module
// prefix (third-party paths stay), files are reduced to base names (no directory, so no local path), runtime and testing frames after
// the first frame are dropped, and control characters never survive. No arguments, values or messages are ever part of a frame.
func sanitizeFrames(frames []runtime.Frame) string {
	var b strings.Builder
	n := 0
	for i, f := range frames {
		if f.Function == "" || (i > 0 && (strings.HasPrefix(f.Function, "runtime.") || strings.HasPrefix(f.Function, "testing."))) {
			continue
		}
		if n == maxStackFrames {
			break
		}
		line := cleanElem(strings.TrimPrefix(f.Function, repoModule)) + " " + cleanElem(baseName(f.File)) + ":" + strconv.Itoa(f.Line)
		if b.Len()+len(line)+1 > maxStackBytes {
			break
		}
		if n > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(line)
		n++
	}
	return b.String()
}

func baseName(file string) string {
	return path.Base(strings.ReplaceAll(file, "\\", "/"))
}

func cleanElem(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x21 || r == 0x7f || r > 0x7e {
			return '?'
		}
		return r
	}, s)
}

func isStack(v slog.Value) bool {
	_, ok := v.Any().(stackValue)
	return ok && v.Kind() == slog.KindAny
}

// splitStack separates the trusted typed stack values (at any group depth) from the other attributes. Groups keep their key on both
// sides; a group left empty on a side is dropped from that side.
func splitStack(as []slog.Attr) (rest, stk []slog.Attr) {
	for _, a := range as {
		v := a.Value.Resolve()
		switch {
		case isStack(v):
			stk = append(stk, a)
		case v.Kind() == slog.KindGroup:
			r, s := splitStack(v.Group())
			if len(s) > 0 {
				stk = append(stk, slog.Attr{Key: a.Key, Value: slog.GroupValue(s...)})
			}
			if len(r) > 0 || len(s) == 0 {
				rest = append(rest, slog.Attr{Key: a.Key, Value: slog.GroupValue(r...)})
			}
		default:
			rest = append(rest, a)
		}
	}
	return rest, stk
}

// keepLastStack reduces the stack attributes (possibly nested in groups) to the last one in attribute order, keeping its group path, so a
// record carries at most one stack. Precedence: record attribute over the latest With over older With (WithAttrs replaces, never appends).
func keepLastStack(stk []slog.Attr) []slog.Attr {
	if len(stk) == 0 {
		return nil
	}
	last := stk[len(stk)-1]
	if v := last.Value.Resolve(); v.Kind() == slog.KindGroup {
		inner := keepLastStack(v.Group())
		if len(inner) == 0 {
			return keepLastStack(stk[:len(stk)-1])
		}
		return []slog.Attr{{Key: last.Key, Value: slog.GroupValue(inner...)}}
	}
	return []slog.Attr{last}
}
