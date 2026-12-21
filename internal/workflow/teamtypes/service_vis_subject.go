package teamtypes

import "github.com/google/uuid"

// HiddenView is StatusVisibility of the contract.
type HiddenView struct {
	TeamID    uuid.UUID   `json:"team_id"`
	HiddenFor []HiddenFor `json:"hidden_for"`
}

// HiddenFor2 is the comparable identity of a subject.
type HiddenFor2 struct {
	Type, Member string
	ID           uuid.UUID
}

func (k HiddenFor2) String() string { return k.Type + "/" + k.Member + "/" + k.ID.String() }

func key(h HiddenFor) HiddenFor2 {
	k := HiddenFor2{Type: h.SubjectType, Member: h.MemberType}
	switch {
	case h.RoleID != nil:
		k.ID = *h.RoleID
	case h.GroupID != nil:
		k.ID = *h.GroupID
	}
	return k
}

func checkSubject(i int, h HiddenFor) error {
	path := "hidden_for[" + itoa(i) + "]"
	roles, groups, member := h.RoleID != nil, h.GroupID != nil, h.MemberType != ""
	ok := false
	switch h.SubjectType {
	case "everyone":
		ok = !roles && !groups && !member
	case "role":
		ok = roles && !groups && !member
	case "group":
		ok = groups && !roles && !member
	case "member_type":
		ok = member && !roles && !groups && (h.MemberType == "internal" || h.MemberType == "customer" || h.MemberType == "guest")
	default:
		return field(path+".subject_type", "invalid_enum", "Unknown subject type.")
	}
	if !ok {
		return field(path, "workflow.invalid_subject", "Exactly the id that the subject type names must be set.")
	}
	return nil
}
