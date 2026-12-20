package customers

import (
	"encoding/json"

	"github.com/google/uuid"
)

func (s *Service) open(token string, bind []byte) (*Cursor, error) {
	if token == "" {
		return nil, nil
	}
	if s.opt.Ring == nil {
		return nil, ErrNoCursorKey
	}
	raw, err := s.opt.Ring.Open(cursorPurpose, bind, token)
	var c cursorBody
	if err != nil || json.Unmarshal(raw, &c) != nil || c.I == uuid.Nil || !cursorValueOK(c) {
		return nil, BadCursor()
	}
	return &Cursor{Val: c.V, Null: c.N, ID: c.I}, nil
}

// cursorValueOK keeps a sealed but foreign-typed value away from the SQL cast (the MAC already binds it; this is the second line).
func cursorValueOK(c cursorBody) bool {
	return c.N || c.V != ""
}

func (s *Service) page(rows []Customer, curs []Cursor, n int, bind []byte) (hasNext bool, end *string, out []Customer, err error) {
	if len(rows) > n {
		rows, curs, hasNext = rows[:n], curs[:n], true
	}
	if len(rows) == 0 {
		return false, nil, rows, nil
	}
	if s.opt.Ring == nil {
		return false, nil, nil, ErrNoCursorKey
	}
	tok, err := s.opt.Ring.Seal(cursorPurpose, bind, sealBody(curs[len(rows)-1]))
	if err != nil {
		return false, nil, nil, err
	}
	return hasNext, &tok, rows, nil
}
