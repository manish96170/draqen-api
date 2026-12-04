package idempotency

import "strings"

const (
	scopeHTTP  = "http:"
	maxKeyLen  = 255
	systemKind = "system"
)

var externalKinds = map[string]bool{"inwh": true, "intg": true, "import": true, "ext": true}

// Scope returns "http:POST /v1/issues"; the credential is a separate key part. An empty method or template returns "" and Begin refuses it.
func Scope(method, routeTemplate string) string {
	if strings.TrimSpace(method) == "" || routeTemplate == "" {
		return ""
	}
	return scopeHTTP + strings.ToUpper(method) + " " + routeTemplate
}

// ExternalScope returns "inwh:<endpoint>", "ext:<source>", "import:<job>" or "intg:<id>"; any other kind or an empty id returns "" and
// Begin refuses it (fail closed).
func ExternalScope(kind, id string) string {
	if !externalKinds[kind] || id == "" {
		return ""
	}
	return kind + ":" + id
}

// credentialRef renders the credential_ref column; "" when the credential is not one of the closed kinds.
func credentialRef(c CredentialRef) string {
	switch {
	case c.Kind == systemKind && c.ID == "":
		return systemKind
	case (c.Kind == "apikey" || c.Kind == "oauth" || c.Kind == "session") && c.ID != "":
		return c.Kind + ":" + c.ID
	}
	return ""
}

// validKey checks the isolation rules before any SQL: workspace set, closed credential, scope and credential agree (an http scope never
// runs as system, an internal scope always does), key 1..255 printable characters.
func validKey(k Key) bool {
	ref := credentialRef(k.Credential)
	if k.Workspace == [16]byte{} || ref == "" || k.Scope == "" || k.Value == "" {
		return false
	}
	isHTTP := strings.HasPrefix(k.Scope, scopeHTTP)
	kind, _, ext := strings.Cut(k.Scope, ":")
	if !isHTTP && (!ext || !externalKinds[kind]) || isHTTP != (ref != systemKind) {
		return false
	}
	n := 0
	for _, r := range k.Value {
		if r < 0x20 || r == 0x7f || r == 0xfffd {
			return false
		}
		n++
	}
	return n <= maxKeyLen
}
