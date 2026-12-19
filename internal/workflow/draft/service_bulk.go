package draft

import (
	"github.com/google/uuid"
)

// Modes of transition.bulk_set.
const (
	BulkAllowAll = "allow_all"
	BulkLinear   = "linear"
	BulkClear    = "clear"
)

type cell struct {
	From    uuid.UUID `json:"from_status_id"`
	To      uuid.UUID `json:"to_status_id"`
	Enabled bool      `json:"enabled"`
}

func (d *Doc) transitionBulkSet(raw []byte, env Env) error {
	var a struct {
		Cells []cell `json:"cells"`
		Mode  string `json:"mode"`
	}
	if err := decodeArgs(raw, &a); err != nil {
		return err
	}
	if len(a.Cells) == 0 && a.Mode == "" {
		return opErr(CodeArgsInvalid, "/args", "cells or mode is required")
	}
	for i, c := range a.Cells {
		if err := d.checkEdge(&c.From, c.To); err != nil {
			oe := err.(*OpError)
			oe.Path = "/args/cells/" + itoa(i)
			return oe
		}
	}
	if err := d.applyMode(a.Mode, env); err != nil {
		return err
	}
	for _, c := range a.Cells {
		from := c.From
		i := d.edge(&from, c.To)
		switch {
		case i >= 0:
			d.Transitions[i].IsEnabled = c.Enabled
		case c.Enabled:
			d.Transitions = append(d.Transitions, d.newEdge(nil, &from, c.To, env))
		}
	}
	return nil
}

// applyMode lays down the base matrix of a mode. allow_all enables every status pair; linear keeps exactly the pairs that lead to a strictly later
// category (wildcard edges are dropped); clear removes every edge. Existing edges that stay keep their id, ACL and gates.
func (d *Doc) applyMode(mode string, env Env) error {
	switch mode {
	case "":
		return nil
	case BulkClear:
		d.Transitions = []Transition{}
		return nil
	case BulkAllowAll, BulkLinear:
	default:
		return opErr(CodeArgsInvalid, "/args/mode", "mode is allow_all, linear or clear")
	}
	want := map[[2]uuid.UUID]bool{}
	for _, f := range d.Statuses {
		for _, t := range d.Statuses {
			if f.ID != t.ID && (mode == BulkAllowAll || rank(t.Category) > rank(f.Category)) {
				want[[2]uuid.UUID{f.ID, t.ID}] = true
			}
		}
	}
	if mode == BulkLinear {
		d.keepEdges(want)
	}
	for _, f := range d.Statuses {
		for _, t := range d.Statuses {
			from := f.ID
			if !want[[2]uuid.UUID{f.ID, t.ID}] {
				continue
			}
			if i := d.edge(&from, t.ID); i >= 0 {
				d.Transitions[i].IsEnabled = true
			} else {
				d.Transitions = append(d.Transitions, d.newEdge(nil, &from, t.ID, env))
			}
		}
	}
	return nil
}

func (d *Doc) keepEdges(want map[[2]uuid.UUID]bool) {
	out := d.Transitions[:0]
	for _, t := range d.Transitions {
		if t.FromStatusID != nil && want[[2]uuid.UUID{*t.FromStatusID, t.ToStatusID}] {
			out = append(out, t)
		}
	}
	d.Transitions = out
}

func rank(category string) int {
	for i, c := range Categories {
		if c == category {
			return i
		}
	}
	return -1
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}
