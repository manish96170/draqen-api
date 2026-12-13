package migrate

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
)

// maxEventNesting bounds container nesting independently of the decoder's own cap, which differs between Go versions.
const maxEventNesting = 1000

var errDuplicateKey = errors.New("migrate: duplicate or ambiguous object key")

// RejectDuplicateKeys scans raw JSON token by token and fails when any object, at any depth, holds two keys that are equal or equal ignoring
// case. encoding/json keeps the last of two equal keys and matches field names case-insensitively, so without this scan a payload can say
// one thing to a reader and another to the decoder. Malformed JSON is also an error.
func RejectDuplicateKeys(raw []byte) error { return RejectDuplicateKeysToDepth(raw, -1) }

// RejectDuplicateKeysToDepth is RejectDuplicateKeys that tracks keys only in containers nested at most depth levels deep (1 is the top-level
// object). Containers below that are skipped without key tracking, at any depth; they must still be well-formed JSON. A negative depth checks all.
// The scan is iterative: nesting costs heap, never stack.
func RejectDuplicateKeysToDepth(raw []byte, depth int) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	var stack []scanFrame
	started := false // a payload with no token at all is not JSON
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			if len(stack) != 0 || !started {
				return io.ErrUnexpectedEOF
			}
			return nil
		}
		if err != nil {
			return err
		}
		started = true
		if len(stack) == 0 && !isDelim(tok) {
			return errDuplicateKey
		}
		if n := len(stack); n > 0 && stack[n-1].wantKey && !isDelim(tok) {
			key, ok := tok.(string)
			if !ok {
				return errDuplicateKey
			}
			if f := &stack[n-1]; f.keys != nil {
				lk := strings.ToLower(key)
				if f.keys[lk] {
					return errDuplicateKey
				}
				f.keys[lk] = true
			}
			stack[n-1].wantKey = false
			continue
		}
		d, ok := tok.(json.Delim)
		if !ok {
			afterValue(stack)
			continue
		}
		switch d {
		case '{', '[':
			if len(stack) >= maxEventNesting {
				return errDuplicateKey
			}
			f := scanFrame{isObj: d == '{', wantKey: d == '{'}
			if d == '{' && (depth < 0 || len(stack)+1 <= depth) {
				f.keys = map[string]bool{}
			}
			stack = append(stack, f)
		default:
			stack = stack[:len(stack)-1]
			afterValue(stack)
			if len(stack) == 0 {
				_, err := dec.Token()
				return map[bool]error{true: nil, false: errDuplicateKey}[errors.Is(err, io.EOF)]
			}
		}
	}
}

func isDelim(t json.Token) bool { _, ok := t.(json.Delim); return ok }

// scanFrame is one open container. keys is nil for an array and for an object beyond the depth limit.
type scanFrame struct {
	keys    map[string]bool
	isObj   bool
	wantKey bool
}

// afterValue: a value of the enclosing object is complete, so the next token is a key again.
func afterValue(stack []scanFrame) {
	if n := len(stack); n > 0 {
		stack[n-1].wantKey = stack[n-1].isObj
	}
}

// topLevelKeysExact reports whether every key of the top-level object of raw is exactly one of names (case-sensitive).
func topLevelKeysExact(raw []byte, names ...string) bool {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return false
	}
	for k := range m {
		found := false
		for _, n := range names {
			found = found || k == n
		}
		if !found {
			return false
		}
	}
	return true
}
