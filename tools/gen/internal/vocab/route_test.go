package vocab

import "testing"

func TestRoutingConditionalAuditAndSIEM(t *testing.T) {
	var e Event
	routing(&e, "AU (security) SIEM RT")
	if !e.Audit || e.AuditNote != "security" || len(e.Consumers) != 3 || len(e.Topics) != 1 || e.Topics[0] != "events-audit-siem.fifo" {
		t.Errorf("got %+v", e)
	}
}
