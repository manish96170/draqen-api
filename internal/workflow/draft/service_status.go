package draft

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/google/uuid"
)

var colorRE = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

const defaultColor = "#8A8F98"

func validCategory(c string) bool {
	for _, k := range Categories {
		if k == c {
			return true
		}
	}
	return false
}

func defaultable(c string) bool { return c == "triage" || c == "backlog" || c == "unstarted" }

func (d *Doc) liveCount() int { return len(d.Statuses) }

func (d *Doc) statusAdd(raw []byte, env Env) error {
	var a struct {
		ID              *uuid.UUID        `json:"id"`
		NameI18n        map[string]string `json:"name_i18n"`
		Category        string            `json:"category"`
		Color           string            `json:"color"`
		CustomerLabel   map[string]string `json:"customer_label"`
		DescriptionI18n map[string]string `json:"description_i18n"`
		AfterStatusID   *uuid.UUID        `json:"after_status_id"`
	}
	if err := decodeArgs(raw, &a); err != nil {
		return err
	}
	if err := checkI18n("/args/name_i18n", a.NameI18n, true); err != nil {
		return err
	}
	if !validCategory(a.Category) {
		return opErr(CodeArgsInvalid, "/args/category", "unknown category %q", a.Category)
	}
	if a.Color == "" {
		a.Color = defaultColor
	}
	if !colorRE.MatchString(a.Color) {
		return opErr(CodeArgsInvalid, "/args/color", "color must be #RRGGBB")
	}
	st := Status{NameI18n: a.NameI18n, DescriptionI18n: a.DescriptionI18n, Category: a.Category, Color: a.Color, CustomerLabel: a.CustomerLabel}
	// Retry convergence: statuses are unique by lower(name_default) in a workflow (03 3.2), so a replayed add finds its status by that natural key
	// and is a no-op when the content matches, whether or not the client sent an id.
	if i := d.statusByName(NameDefault(a.NameI18n)); i >= 0 {
		have := d.Statuses[i]
		if (a.ID == nil || *a.ID == have.ID) && same(have, withID(st, have.ID), true) {
			return nil
		}
		return opErr(CodeNameInUse, "/args/name_i18n", "a status named %q already exists", NameDefault(a.NameI18n))
	}
	id := env.id()
	if a.ID != nil {
		id = *a.ID
	}
	st.ID = id
	if i := d.status(id); i >= 0 {
		return opErr(CodeIDInUse, "/args/id", "id %s is already used", id)
	}
	for _, del := range d.Deletions {
		if del.StatusID == id {
			return opErr(CodeIDInUse, "/args/id", "id %s is already used", id)
		}
	}
	if d.liveCount() >= MaxStatuses {
		return opErr(CodeTooManyStatuses, "/args", "a workflow holds at most %d statuses", MaxStatuses)
	}
	key, err := d.statusSlot(a.AfterStatusID, uuid.Nil, a.AfterStatusID == nil)
	if err != nil {
		return err
	}
	st.SortKey = key
	d.Statuses = append(d.Statuses, st)
	return nil
}

// same compares the content of a retried add; the sort key is ignored (placement was decided by the first apply).
func same(have, want Status, _ bool) bool {
	have.SortKey, want.SortKey = "", ""
	a, _ := json.Marshal(have)
	b, _ := json.Marshal(want)
	return string(a) == string(b)
}

func withID(s Status, id uuid.UUID) Status { s.ID = id; return s }

func (d *Doc) statusByName(name string) int {
	for i, s := range d.Statuses {
		if strings.EqualFold(NameDefault(s.NameI18n), name) {
			return i
		}
	}
	return -1
}
