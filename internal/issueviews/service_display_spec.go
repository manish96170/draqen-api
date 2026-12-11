package issueviews

// Rules of DisplayOptions v1.1 (F08 3.2, contract/issue-views-display.yaml). Unknown keys are rejected at every level.
var (
	str64  = rule{kind: kString, max: 64}
	str200 = rule{kind: kString, max: 200}
	boolR  = rule{kind: kBool}
)

func strList(maxItems int64, item rule) rule { return rule{kind: kArray, max: maxItems, item: &item} }

func closed(props map[string]rule) rule { return rule{kind: kObject, props: props} }

var displayRule = closed(map[string]rule{
	"v":        {kind: kInt, min: 1, max: 1},
	"layout":   {kind: kString, enum: []string{"list", "table", "board", "timeline", "graph"}},
	"group_by": strList(2, str64),
	"order_by": strList(3, rule{kind: kOpaque, max: 8}),
	"columns": strList(40, rule{kind: kObject, required: []string{"key"}, props: map[string]rule{
		"key": str64, "visible": boolR, "width": {kind: kInt, min: 40, max: 800, nullable: true},
	}}),
	"show_sub_issues":   boolR,
	"sub_issue_depth":   {kind: kInt, min: 0, max: 5},
	"show_empty_groups": boolR,
	"density":           {kind: kString, enum: []string{"compact", "comfortable"}},
	"board": closed(map[string]rule{
		"swimlane":           {kind: kString, max: 64, nullable: true},
		"column_by":          str64,
		"hide_empty_columns": boolR,
		"wip_limits":         {kind: kMap, max: 100, item: &rule{kind: kInt, min: 1, max: 1 << 31}},
		"card_fields":        strList(40, str64),
		"collapsed_columns":  strList(100, str200),
	}),
	"timeline": closed(map[string]rule{
		"zoom":        {kind: kString, enum: []string{"week", "month", "quarter"}},
		"start_field": str64, "end_field": str64,
	}),
	"graph": closed(map[string]rule{
		"edge_types": strList(4, rule{kind: kString, enum: []string{"blocks", "relates", "duplicate", "parent"}}),
		"root":       {kind: kString, max: 64, nullable: true},
		"hops":       {kind: kInt, min: 1, max: 4},
	}),
	"table": closed(map[string]rule{"frozen_columns": {kind: kInt, min: 0, max: 3}}),
})

var collapsedRule = strList(500, str200)
