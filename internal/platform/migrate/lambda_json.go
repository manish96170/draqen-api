package migrate

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
)

var errDuplicateKey = errors.New("migrate: duplicate or ambiguous object key")

// RejectDuplicateKeys scans raw JSON token by token and fails when any object, at any depth, holds two keys that are equal or equal ignoring
// case. encoding/json keeps the last of two equal keys and matches field names case-insensitively, so without this scan a payload can say
// one thing to a reader and another to the decoder. Malformed JSON is also an error.
func RejectDuplicateKeys(raw []byte) error { return RejectDuplicateKeysToDepth(raw, -1) }

// RejectDuplicateKeysToDepth is RejectDuplicateKeys that only checks objects up to depth levels (1 is the top-level object); a negative depth
// checks all. Nested structure is still required to be well-formed JSON.
func RejectDuplicateKeysToDepth(raw []byte, depth int) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if err := scanValue(dec, depth); err != nil {
		return err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return errDuplicateKey
	}
	return nil
}

func scanValue(dec *json.Decoder, depth int) error {
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	d, ok := tok.(json.Delim)
	if !ok {
		return nil
	}
	if d == '[' {
		for dec.More() {
			if err := scanValue(dec, depth-1); err != nil {
				return err
			}
		}
		_, err = dec.Token()
		return err
	}
	seen := map[string]bool{}
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return err
		}
		key, _ := kt.(string)
		lk := strings.ToLower(key)
		if depth != 0 && seen[lk] {
			return errDuplicateKey
		}
		seen[lk] = true
		if err := scanValue(dec, depth-1); err != nil {
			return err
		}
	}
	_, err = dec.Token()
	return err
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
