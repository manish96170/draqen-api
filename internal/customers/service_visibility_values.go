package customers

import (
	"encoding/json"
	"regexp"

	"github.com/google/uuid"
)

func (w *filterWalker) customVisible(key string) bool {
	if w.s.opt.CustomFields == nil || !customKeyRE.MatchString(key) {
		return false
	}
	ok, err := w.s.opt.CustomFields.CustomerVisible(w.ctx, w.q, w.ws, key)
	return err == nil && ok
}

func validValue(class, op string, raw json.RawMessage) bool {
	if op == "null" {
		var b bool
		return json.Unmarshal(raw, &b) == nil
	}
	if op == "in" || op == "nin" {
		var arr []json.RawMessage
		if json.Unmarshal(raw, &arr) != nil || len(arr) == 0 || len(arr) > MaxFilterLeaves*5 {
			return false
		}
		for _, e := range arr {
			if !scalarOK(class, e) {
				return false
			}
		}
		return true
	}
	if op != "eq" && op != "neq" && (class == "id" || class == "category") {
		return false
	}
	return scalarOK(class, raw)
}

func scalarOK(class string, raw json.RawMessage) bool {
	var s string
	var n json.Number
	switch class {
	case "id":
		if json.Unmarshal(raw, &s) != nil {
			return false
		}
		_, err := uuid.Parse(s)
		return err == nil
	case "category":
		return json.Unmarshal(raw, &s) == nil && categories[s]
	case "priority":
		if json.Unmarshal(raw, &n) != nil {
			return false
		}
		i, err := n.Int64()
		return err == nil && i >= 0 && i <= 4
	case "date":
		return json.Unmarshal(raw, &s) == nil && dateRE.MatchString(s)
	}
	return json.Unmarshal(raw, &s) == nil && len(s) <= 200 || json.Unmarshal(raw, &n) == nil
}

var (
	categories  = map[string]bool{"triage": true, "backlog": true, "unstarted": true, "started": true, "completed": true, "canceled": true}
	dateRE      = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}(T[0-9:.]+(Z|[+-]\d{2}:\d{2}))?$`)
	customKeyRE = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)
)
