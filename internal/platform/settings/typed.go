package settings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// ErrTypeMismatch: T cannot hold the value_type of the key.
var ErrTypeMismatch = errors.New("settings: Go type does not match the value_type of the key")

var uuidType = reflect.TypeFor[uuid.UUID]()

// fits says whether T can hold a value of valueType: bool for bool, any integer kind for int, string for string and enum, uuid.UUID, *uuid.UUID
// or string for uuid_ref (null decodes to the zero value or nil), anything for json.
func fits(t reflect.Type, valueType string) bool {
	switch valueType {
	case "bool":
		return t.Kind() == reflect.Bool
	case "int":
		switch t.Kind() {
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64, reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			return true
		}
	case "string", "enum":
		return t.Kind() == reflect.String
	case "uuid_ref":
		return t == uuidType || t == reflect.PointerTo(uuidType) || t.Kind() == reflect.String
	case "json":
		return true
	}
	return false
}

// CheckType is the boot-time lint of Get: a nil error says T matches the value_type of key in r.
func CheckType[T any](r Registry, key Key) error {
	d, ok := r.Def(key)
	if !ok {
		return fmt.Errorf("%w: %q", ErrUnknownKey, key)
	}
	if t := reflect.TypeFor[T](); !fits(t, d.ValueType) {
		return fmt.Errorf("%w: %q is %s, not %s", ErrTypeMismatch, key, d.ValueType, t)
	}
	return nil
}

type registered interface{ Registry() Registry }

// Get is the typed read. When s exposes its registry the type is checked first, so a mismatch is an error and never a silent zero value.
func Get[T any](ctx context.Context, s Service, q db.Querier, ws uuid.UUID, key Key, c Context) (T, error) {
	var zero T
	if r, ok := s.(registered); ok {
		if err := CheckType[T](r.Registry(), key); err != nil {
			return zero, err
		}
	}
	res, err := s.Resolve(ctx, q, ws, key, c)
	if err != nil {
		return zero, err
	}
	var v T
	if err := json.Unmarshal(res.Value, &v); err != nil {
		return zero, fmt.Errorf("%w: %q: %w", ErrTypeMismatch, key, err)
	}
	return v, nil
}
