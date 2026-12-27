package filter

import (
	"encoding/json"
	"math/big"
	"regexp"
	"strconv"
	"time"
)

// CursorCodec is the strict Go and SQL representation of one static order column.
type CursorCodec string

const (
	CodecText    CursorCodec = "text"
	CodecInt8    CursorCodec = "int8"
	CodecNumeric CursorCodec = "numeric"
	CodecTime    CursorCodec = "timestamptz"
	CodecDate    CursorCodec = "date"
	CodecUUID    CursorCodec = "uuid"
)

const maxCursorDecimalLen = 32

var cursorDecimal = regexp.MustCompile(`^(0|[1-9][0-9]*)(\.[0-9]+)?$`)

func (c CursorCodec) decode(v any) (any, bool) {
	if v == nil {
		return nil, true
	}
	s, stringOK := v.(string)
	switch c {
	case CodecText:
		return s, stringOK
	case CodecInt8:
		switch n := v.(type) {
		case int:
			return int64(n), true
		case int64:
			return n, true
		}
		n, ok := v.(json.Number)
		if !ok {
			return nil, false
		}
		i, err := strconv.ParseInt(n.String(), 10, 64)
		return i, err == nil
	case CodecNumeric:
		if n, ok := v.(json.Number); ok {
			s = n.String()
			stringOK = true
		}
		if !stringOK || len(s) == 0 || len(s) > maxCursorDecimalLen || !cursorDecimal.MatchString(s) {
			return nil, false
		}
		_, ok := new(big.Rat).SetString(s)
		return s, ok
	case CodecTime:
		if t, ok := v.(time.Time); ok {
			return t, true
		}
		if !stringOK {
			return nil, false
		}
		t, err := time.Parse(time.RFC3339Nano, s)
		return t, err == nil
	case CodecDate:
		if t, ok := v.(time.Time); ok {
			return t, true
		}
		if !stringOK {
			return nil, false
		}
		t, err := time.Parse("2006-01-02", s)
		if err == nil {
			return t, true
		}
		t, err = time.Parse(time.RFC3339Nano, s)
		return t, err == nil
	default:
		return nil, false
	}
}

func (c CursorCodec) cast() string { return "::" + string(c) }
