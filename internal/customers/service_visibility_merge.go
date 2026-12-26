package customers

import (
	"encoding/json"

	"github.com/google/uuid"
)

func validateSettingsPatch(in SettingsPatch) error {
	var f fields
	if in.Ref == "" || len(in.Ref) > 255 {
		f.add("customer_id", "invalid", "A uuid or a slug.")
	}
	if in.ExpectedVersion != nil && *in.ExpectedVersion < 1 {
		f.add("expected_version", "invalid", "At least 1.")
	}
	if m := in.Mode.Val; in.Mode.Set && m != nil && *m != "org" && *m != "own" {
		f.add("visibility_mode", "invalid", "One of org, own or null.")
	}
	if a := in.AssigneeDisplay.Val; in.AssigneeDisplay.Set && a != nil && *a != "names" && *a != "team" && *a != "hidden" {
		f.add("assignee_display", "invalid", "One of names, team, hidden or null.")
	}
	return f.err()
}

// mergeSettings applies the patch to the stored row: absent keeps, null clears. filter is the validated canonical filter (nil = none).
func mergeSettings(old Customer, in SettingsPatch, filter json.RawMessage) Customer {
	c := old
	c.VisibilityMode = orKeep(in.Mode, old.VisibilityMode)
	c.HideLabelID = orKeep(in.HideLabelID, old.HideLabelID)
	c.AssigneeDisplay = orKeep(in.AssigneeDisplay, old.AssigneeDisplay)
	if in.Filter.Set {
		c.VisibilityFilter = filter
	}
	return c
}

func changedSettings(old, next Customer, filterChanged bool) []string {
	out := []string{}
	if !sameStr(old.VisibilityMode, next.VisibilityMode) {
		out = append(out, "visibility_mode")
	}
	if filterChanged {
		out = append(out, "visibility_filter")
	}
	if !sameUUID(old.HideLabelID, next.HideLabelID) {
		out = append(out, "hide_label_id")
	}
	if !sameStr(old.AssigneeDisplay, next.AssigneeDisplay) {
		out = append(out, "assignee_display")
	}
	return out
}

func sameStr(a, b *string) bool { return (a == nil && b == nil) || (a != nil && b != nil && *a == *b) }

func sameUUID(a, b *uuid.UUID) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}
