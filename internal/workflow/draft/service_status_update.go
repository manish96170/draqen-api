package draft

import (
	"encoding/json"

	"github.com/google/uuid"
)

func (d *Doc) statusUpdate(raw []byte) error {
	var a struct {
		ID              uuid.UUID         `json:"id"`
		NameI18n        map[string]string `json:"name_i18n"`
		Category        *string           `json:"category"`
		Color           *string           `json:"color"`
		CustomerLabel   json.RawMessage   `json:"customer_label"`
		DescriptionI18n json.RawMessage   `json:"description_i18n"`
		IsDefault       *bool             `json:"is_default"`
		SystemKey       json.RawMessage   `json:"system_key"`
	}
	if err := decodeArgs(raw, &a); err != nil {
		return err
	}
	i := d.status(a.ID)
	if i < 0 {
		return opErr(CodeStatusNotFound, "/args/id", "status %s is not in the draft", a.ID)
	}
	s := d.Statuses[i]
	if err := applyStatusFields(&s, a.NameI18n, a.Category, a.Color); err != nil {
		return err
	}
	if j := d.statusByName(NameDefault(s.NameI18n)); j >= 0 && j != i {
		return opErr(CodeNameInUse, "/args/name_i18n", "a status named %q already exists", NameDefault(s.NameI18n))
	}
	if err := clearable("/args/customer_label", a.CustomerLabel, &s.CustomerLabel); err != nil {
		return err
	}
	if err := clearable("/args/description_i18n", a.DescriptionI18n, &s.DescriptionI18n); err != nil {
		return err
	}
	if a.IsDefault != nil {
		s.IsDefault = *a.IsDefault
	}
	if err := d.applySystemKey(&s, a.SystemKey); err != nil {
		return err
	}
	if s.IsDefault && !defaultable(s.Category) {
		return opErr(CodeArgsInvalid, "/args/is_default", "a default status is triage, backlog or unstarted")
	}
	if s.IsDefault {
		for j := range d.Statuses {
			d.Statuses[j].IsDefault = false
		}
	}
	d.Statuses[i] = s
	return nil
}

func applyStatusFields(s *Status, name map[string]string, cat, color *string) error {
	if len(name) > 0 {
		if err := checkI18n("/args/name_i18n", name, true); err != nil {
			return err
		}
		s.NameI18n = name
	}
	if cat != nil {
		if !validCategory(*cat) {
			return opErr(CodeArgsInvalid, "/args/category", "unknown category %q", *cat)
		}
		s.Category = *cat
	}
	if color != nil {
		if !colorRE.MatchString(*color) {
			return opErr(CodeArgsInvalid, "/args/color", "color must be #RRGGBB")
		}
		s.Color = *color
	}
	return nil
}

func clearable(path string, raw json.RawMessage, dst *map[string]string) error {
	if !present(raw) {
		return nil
	}
	if isNull(raw) {
		*dst = nil
		return nil
	}
	var m map[string]string
	if err := json.Unmarshal(raw, &m); err != nil {
		return opErr(CodeArgsInvalid, path, "%v", err)
	}
	if err := checkI18n(path, m, false); err != nil {
		return err
	}
	*dst = m
	return nil
}

func (d *Doc) applySystemKey(s *Status, raw json.RawMessage) error {
	if !present(raw) {
		if s.SystemKey == "duplicate" && s.Category != "canceled" {
			return opErr(CodeArgsInvalid, "/args/category", "the duplicate target is canceled")
		}
		return nil
	}
	if isNull(raw) {
		s.SystemKey = ""
		return nil
	}
	var k string
	if err := json.Unmarshal(raw, &k); err != nil || (k != "duplicate" && k != "reopen_target") {
		return opErr(CodeArgsInvalid, "/args/system_key", "system_key is duplicate, reopen_target or null")
	}
	if k == "duplicate" && s.Category != "canceled" {
		return opErr(CodeArgsInvalid, "/args/system_key", "the duplicate target is canceled")
	}
	for _, o := range d.Statuses {
		if o.ID != s.ID && o.SystemKey == k {
			return opErr(CodeSystemKeyTaken, "/args/system_key", "system_key %q is held by another status", k)
		}
	}
	s.SystemKey = k
	return nil
}

func (d *Doc) statusReorder(raw []byte) error {
	var a struct {
		ID            uuid.UUID  `json:"id"`
		AfterStatusID *uuid.UUID `json:"after_status_id"`
	}
	if err := decodeArgs(raw, &a); err != nil {
		return err
	}
	i := d.status(a.ID)
	if i < 0 {
		return opErr(CodeStatusNotFound, "/args/id", "status %s is not in the draft", a.ID)
	}
	if a.AfterStatusID != nil && *a.AfterStatusID == a.ID {
		return opErr(CodeArgsInvalid, "/args/after_status_id", "a status cannot follow itself")
	}
	key, err := d.statusSlot(a.AfterStatusID, a.ID, false)
	if err != nil {
		return err
	}
	d.Statuses[i].SortKey = key
	return nil
}
