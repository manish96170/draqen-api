package filter

import (
	"encoding/json"
	"strconv"
	"time"
)

// CursorCodec is the strict Go and SQL representation of one static order column.
type CursorCodec string

const (
	CodecText CursorCodec = "text"
	CodecInt8 CursorCodec = "int8"
	CodecTime CursorCodec = "timestamptz"
	CodecDate CursorCodec = "date"
	CodecUUID CursorCodec = "uuid"
)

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
