package validate

import "github.com/manish96170/draqen-api/internal/workflow/draft"

// checkACL is RULE-11: a restricted transition needs at least one allow row. A role or group that no longer exists does not count as a row
// (the cascade of 01 removes it), so a transition left with only missing subjects fails too, and each missing subject is a warning.
func checkACL(c *collector, d draft.Doc, f Facts) {
	for i, t := range d.Transitions {
		if t.AccessMode != "restricted" {
			continue
		}
		allows := 0
		for j, s := range t.ACL {
			p := "/transitions/" + itoa(i) + "/acl/" + itoa(j)
			if unknownFact(c, s, f, p) {
				continue
			}
			if missing(s, f) {
				c.warn(CodeACLSubjectMissing, p, map[string]any{"subject_type": s.SubjectType})
				continue
			}
			if s.Effect == "allow" {
				allows++
			}
		}
		if allows == 0 {
			c.err(CodeACLEmptyAllow, "/transitions/"+itoa(i)+"/acl", nil)
		}
	}
}

func missing(s draft.Subject, f Facts) bool {
	switch s.SubjectType {
	case "role":
		return s.RoleID != nil && f.RoleExists != nil && !f.RoleExists(*s.RoleID)
	case "group":
		return s.GroupID != nil && f.GroupExists != nil && !f.GroupExists(*s.GroupID)
	}
	return false
}

// unknownFact reports an ACL subject whose existence cannot be judged because the existence function was not supplied (fail closed).
func unknownFact(c *collector, s draft.Subject, f Facts, path string) bool {
	switch {
	case s.SubjectType == "role" && f.RoleExists == nil:
		c.err(CodeFactsMissing, path, map[string]any{"fact": "role_exists"})
	case s.SubjectType == "group" && f.GroupExists == nil:
		c.err(CodeFactsMissing, path, map[string]any{"fact": "group_exists"})
	default:
		return false
	}
	return true
}
