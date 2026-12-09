package authz

// ownerFlag reports the F00-U92 owner flag; a nil snapshot or a loader that never sets IsOwner yields false, which denies the Owner
// exception of a conditional gate (fail closed).
func (s *ActorSnapshot) ownerFlag() bool { return s != nil && s.IsOwner }
