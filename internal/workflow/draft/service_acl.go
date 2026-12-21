package draft

import (
	"github.com/google/uuid"
)

type aclEntry struct {
	SubjectType string     `json:"subject_type"`
	RoleID      *uuid.UUID `json:"role_id"`
	GroupID     *uuid.UUID `json:"group_id"`
	MemberType  string     `json:"member_type"`
	Effect      string     `json:"effect"`
}

func (e aclEntry) subject(i int) (Subject, error) {
	p := "/args/entries/" + itoa(i)
	if e.Effect != "allow" && e.Effect != "deny" {
		return Subject{}, opErr(CodeArgsInvalid, p+"/effect", "effect is allow or deny")
	}
	s := Subject{SubjectType: e.SubjectType, Effect: e.Effect}
	switch e.SubjectType {
	case "role":
		if e.RoleID == nil || e.GroupID != nil || e.MemberType != "" {
			return s, opErr(CodeArgsInvalid, p, "a role subject carries role_id only")
		}
		s.RoleID = e.RoleID
	case "group":
		if e.GroupID == nil || e.RoleID != nil || e.MemberType != "" {
			return s, opErr(CodeArgsInvalid, p, "a group subject carries group_id only")
		}
		s.GroupID = e.GroupID
	case "member_type":
		ok := e.MemberType == "internal" || e.MemberType == "customer" || e.MemberType == "guest"
		if !ok || e.RoleID != nil || e.GroupID != nil {
			return s, opErr(CodeArgsInvalid, p, "a member_type subject carries member_type (internal, customer, guest) only")
		}
		s.MemberType = e.MemberType
	default:
		return s, opErr(CodeArgsInvalid, p+"/subject_type", "subject_type is role, group or member_type")
	}
	return s, nil
}

// subjectKey identifies a subject for the DB uniqueness of (transition, subject): the effect is not part of it.
func subjectKey(s Subject) string {
	switch s.SubjectType {
	case "role":
		return "r:" + s.RoleID.String()
	case "group":
		return "g:" + s.GroupID.String()
	}
	return "m:" + s.MemberType
}

func (d *Doc) aclSet(raw []byte) error {
	var a struct {
		TransitionID uuid.UUID  `json:"transition_id"`
		AccessMode   string     `json:"access_mode"`
		Entries      []aclEntry `json:"entries"`
	}
	if err := decodeArgs(raw, &a); err != nil {
		return err
	}
	if !validAccess(a.AccessMode) {
		return opErr(CodeArgsInvalid, "/args/access_mode", "access_mode is everyone or restricted")
	}
	i := d.transition(a.TransitionID)
	if i < 0 {
		return opErr(CodeTransitionNotFound, "/args/transition_id", "transition %s is not in the draft", a.TransitionID)
	}
	if a.AccessMode == "everyone" && len(a.Entries) > 0 {
		return opErr(CodeArgsInvalid, "/args/entries", "an everyone transition has no entries")
	}
	acl := make([]Subject, 0, len(a.Entries))
	seen := map[string]string{}
	for n, e := range a.Entries {
		s, err := e.subject(n)
		if err != nil {
			return err
		}
		k := subjectKey(s)
		if eff, dup := seen[k]; dup {
			if eff == s.Effect {
				continue
			}
			return opErr(CodeArgsInvalid, "/args/entries/"+itoa(n), "the subject is listed with both effects")
		}
		seen[k] = s.Effect
		acl = append(acl, s)
	}
	d.Transitions[i].AccessMode = a.AccessMode
	d.Transitions[i].ACL = acl
	return nil
}
