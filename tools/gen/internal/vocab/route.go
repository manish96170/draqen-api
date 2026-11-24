package vocab

import (
	"regexp"
	"sort"
	"strings"
)

var consumerRe = regexp.MustCompile(`\b(AU|RT|AN|SY|SLA|IX|RU|PS|CI|VM|VZ|SIEM)\b(?: \(([^)]*)\))?`)

// codeTopic maps a consumer code to its queue in events.md 5.1.
var codeTopic = map[string]string{
	"AN": "events-analytics", "SY": "events-sync", "IX": "events-index", "RU": "events-rollups",
	"VM": "events-views", "SLA": "events-sla", "PS": "events-publish", "CI": "events-config",
}

// routing fills Consumers, Audit and Topics from the Other and NT/RL columns.
func routing(e *Event, other string) {
	topics := map[string]bool{}
	for _, m := range consumerRe.FindAllStringSubmatch(other, -1) {
		e.Consumers = append(e.Consumers, m[1])
		switch m[1] {
		case "AU":
			e.Audit, e.AuditNote = true, m[2]
		case "SIEM":
			topics["events-audit-siem.fifo"] = true
		default:
			if t, ok := codeTopic[m[1]]; ok {
				topics[t] = true
			}
		}
	}
	if e.Webhook != "" && e.Webhook != "—" && !strings.HasPrefix(e.Webhook, "→") {
		topics["events-webhooks"] = true
	}
	if strings.Contains(e.NotifyRule, "NT:") {
		topics["events-notifications"] = true
	}
	if strings.Contains(e.NotifyRule, "RL:") {
		topics["events-rules"] = true
	}
	for t := range topics {
		e.Topics = append(e.Topics, t)
	}
	sort.Strings(e.Topics)
}
