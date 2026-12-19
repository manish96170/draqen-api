package filter

// nestedRegistries are the sub registries of relations: the keys a nested filter on the related entity may use. issue, project and
// customer nest as their own registries (NestedFields). Fields flagged cust are the ones a customer or guest may use.
var nestedRegistries = map[string][]Field{
	"user":           {sid("id").cust(), str("name").cust()},
	"label":          {sid("id").cust(), str("name").cust(), bl("is_customer_visible").cust()},
	"state":          {sid("id").cust(), str("name").cust(), enm("type", states...).cust()},
	"team":           {sid("id"), str("key"), str("name")},
	"cycle":          {sid("id"), str("name"), num("number"), dat("starts_at"), dat("ends_at")},
	"milestone":      {sid("id"), str("name"), dat("target_date")},
	"component":      {sid("id"), str("name")},
	"issue_type":     {sid("id"), str("name")},
	"version":        {sid("id"), str("name"), enm("role", "affects", "fix")},
	"security_level": {sid("id"), str("key"), str("name")},
	"resolution":     {sid("id"), str("name")},
	"tier":           {sid("id"), str("name")},
	"domain":         {str("domain")},
	"project_status": {sid("id"), str("name"), enm("category", "backlog", "planned", "started", "completed", "canceled")},
}
