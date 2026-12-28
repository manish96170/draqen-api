package transports

// Transports is the `transports` object of GET /v1/version. Urls are present only when the transport is on.
type Transports struct {
	Push      string `json:"push"`
	PushURL   string `json:"push_url,omitempty"`
	Collab    string `json:"collab"`
	CollabURL string `json:"collab_url,omitempty"`
}

// URLs are the public endpoints the deployment knows for the transports that are on.
type URLs struct {
	Push   string
	Collab string
}

// Advertise returns none/none for the default (both off, RULE-26) and an url only for a transport that is on.
func Advertise(c Config, u URLs) Transports {
	t := Transports{Push: None, Collab: None}
	if c.Push != "" && c.Push != "off" {
		t.Push, t.PushURL = c.Push, u.Push
	}
	if c.Collab != "" && c.Collab != "off" {
		t.Collab, t.CollabURL = c.Collab, u.Collab
	}
	return t
}
