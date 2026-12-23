package fieldcfg

import "encoding/json"

// EncodeFields is the fields column: the folded items and the definitions the fold used.
func EncodeFields(items []Resolved, defs []CustomDef) ([]byte, error) {
	return json.Marshal(struct {
		Items []Resolved  `json:"items"`
		Defs  []CustomDef `json:"defs"`
	}{items, defs})
}
