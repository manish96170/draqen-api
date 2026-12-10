package authzcache

import (
	"errors"
	"reflect"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

type rowErr struct{ err error }

func (r rowErr) Scan(...any) error { return r.err }

type rowVals struct{ v []any }

func (r rowVals) Scan(dst ...any) error { return assign(dst, r.v) }

func assign(dst, src []any) error {
	for i, d := range dst {
		dv := reflect.ValueOf(d).Elem()
		if src[i] == nil {
			dv.SetZero()
			continue
		}
		sv := reflect.ValueOf(src[i])
		if !sv.Type().AssignableTo(dv.Type()) {
			return errors.New("fake: column type mismatch")
		}
		dv.Set(sv)
	}
	return nil
}

type fakeRows struct {
	rows [][]any
	i    int
}

func (r *fakeRows) Next() bool                                   { r.i++; return r.i < len(r.rows) }
func (r *fakeRows) Scan(dst ...any) error                        { return assign(dst, r.rows[r.i]) }
func (r *fakeRows) Close()                                       {}
func (r *fakeRows) Err() error                                   { return nil }
func (r *fakeRows) CommandTag() pgconn.CommandTag                { return pgconn.CommandTag{} }
func (r *fakeRows) FieldDescriptions() []pgconn.FieldDescription { return nil }
func (r *fakeRows) Values() ([]any, error)                       { return nil, nil }
func (r *fakeRows) RawValues() [][]byte                          { return nil }
func (r *fakeRows) TypeMap() *pgtype.Map                         { return nil }
func (r *fakeRows) Conn() *pgx.Conn                              { return nil }
