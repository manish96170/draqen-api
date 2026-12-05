package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"unicode/utf8"
)

// ErrBadDocument: the document cannot be stored or hashed (not JSON, invalid UTF-8, a lone surrogate or \u0000 escape that jsonb refuses, duplicate
// member names, a number out of range).
var ErrBadDocument = errors.New("config: bad document")

func bad(format string, a ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrBadDocument}, a...)...)
}

// Canonical returns the canonical form of a document, the bytes the checksum hashes, and jsonbExtra, the number of bytes jsonb's text form adds to the
// input (one space after each ':' and ','), for the 5,000,000 byte check on octet_length(document::text).
//
// The form is RFC 8785 (sorted members by UTF-16 code units, JCS strings, ES6 numbers) with one extension: a number that float64 cannot hold exactly is
// written as its exact decimal value, digits then "e" and the signed exponent of the last digit, so two different big numbers never share a hash. It is
// a function of the VALUE of the document, not of its text: 1.0, 1e0 and -0 versus 0 hash as jsonb returns them (jsonb keeps numeric values), which the
// dbtest round trip checks. A document jsonb would refuse is refused here.
func Canonical(doc []byte) (canon []byte, jsonbExtra int, err error) {
	if !utf8.Valid(doc) || !json.Valid(doc) {
		return nil, 0, bad("not UTF-8 JSON")
	}
	if jsonbExtra, err = scanStrings(doc); err != nil {
		return nil, 0, err
	}
	dec := json.NewDecoder(bytes.NewReader(doc))
	dec.UseNumber()
	var out bytes.Buffer
	if err := canonValue(dec, &out); err != nil {
		return nil, 0, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, 0, bad("trailing data")
	}
	return out.Bytes(), jsonbExtra, nil
}

func canonValue(dec *json.Decoder, out *bytes.Buffer) error {
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	switch v := tok.(type) {
	case json.Delim:
		if v == '[' {
			return canonArray(dec, out)
		}
		return canonObject(dec, out)
	case string:
		writeString(out, v)
	case bool:
		out.WriteString(strconv.FormatBool(v))
	case nil:
		out.WriteString("null")
	case json.Number:
		s, err := canonNumber(string(v))
		out.WriteString(s)
		return err
	}
	return nil
}

func canonArray(dec *json.Decoder, out *bytes.Buffer) error {
	out.WriteByte('[')
	for i := 0; dec.More(); i++ {
		if i > 0 {
			out.WriteByte(',')
		}
		if err := canonValue(dec, out); err != nil {
			return err
		}
	}
	out.WriteByte(']')
	_, err := dec.Token()
	return err
}

func canonObject(dec *json.Decoder, out *bytes.Buffer) error {
	members := map[string][]byte{}
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return err
		}
		key, _ := kt.(string)
		if _, dup := members[key]; dup {
			return bad("duplicate member name %q", key)
		}
		var val bytes.Buffer
		if err := canonValue(dec, &val); err != nil {
			return err
		}
		members[key] = val.Bytes()
	}
	keys := make([]string, 0, len(members))
	for k := range members {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return lessUTF16(keys[i], keys[j]) })
	out.WriteByte('{')
	for i, k := range keys {
		if i > 0 {
			out.WriteByte(',')
		}
		writeString(out, k)
		out.WriteByte(':')
		out.Write(members[k])
	}
	out.WriteByte('}')
	_, err := dec.Token()
	return err
}
