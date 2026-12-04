package definition

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"unicode/utf8"
)

var errStrict = errors.New("definition: document is not strict JSON")

type frame struct {
	obj  bool
	key  bool
	keys map[string]struct{}
}

func (f *frame) addKey(k string) error {
	if _, dup := f.keys[k]; dup {
		return errors.New("definition: duplicate object key " + strconv.Quote(k))
	}
	if f.keys == nil {
		f.keys = map[string]struct{}{}
	}
	f.keys[k] = struct{}{}
	f.key = false
	return nil
}

// strictCheck refuses what encoding/json and the schema would read differently or lose: invalid UTF-8, lone surrogate
// escapes, duplicate object keys (compared after unescaping), syntax errors and any data after the first value.
func strictCheck(raw []byte) error {
	if !utf8.Valid(raw) {
		return errors.New("definition: invalid UTF-8")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var stack []frame
	done := func() {
		if n := len(stack); n > 0 && stack[n-1].obj {
			stack[n-1].key = true
		}
	}
	started, finished := false, false
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if finished {
			return errors.New("definition: data after the first JSON value")
		}
		started = true
		switch t := tok.(type) {
		case json.Delim:
			if t == '{' || t == '[' {
				stack = append(stack, frame{obj: t == '{', key: t == '{'})
				continue
			}
			stack = stack[:len(stack)-1]
			done()
			finished = len(stack) == 0
		case string:
			if n := len(stack); n > 0 && stack[n-1].obj && stack[n-1].key {
				if err := stack[n-1].addKey(t); err != nil {
					return err
				}
				continue
			}
			done()
			finished = len(stack) == 0
		default:
			done()
			finished = len(stack) == 0
		}
	}
	if !started || len(stack) != 0 {
		return errStrict
	}
	if !surrogatesPaired(raw) {
		return errors.New("definition: unpaired surrogate escape")
	}
	return nil
}

// surrogatesPaired scans a syntactically valid document: every \uD800-\uDBFF escape must be followed by a \uDC00-\uDFFF
// escape and no \uDC00-\uDFFF escape may stand alone (encoding/json would silently turn them into U+FFFD).
func surrogatesPaired(raw []byte) bool {
	in := false
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		switch {
		case !in:
			in = c == '"'
		case c == '"':
			in = false
		case c == '\\' && raw[i+1] != 'u':
			i++
		case c == '\\':
			r := hex4(raw[i+2 : i+6])
			i += 5
			switch {
			case r >= 0xdc00 && r <= 0xdfff:
				return false
			case r >= 0xd800 && r <= 0xdbff:
				if i+6 >= len(raw) || raw[i+1] != '\\' || raw[i+2] != 'u' {
					return false
				}
				if lo := hex4(raw[i+3 : i+7]); lo < 0xdc00 || lo > 0xdfff {
					return false
				}
				i += 6
			}
		}
	}
	return true
}

func hex4(b []byte) int64 {
	n, _ := strconv.ParseInt(string(b), 16, 32)
	return n
}
