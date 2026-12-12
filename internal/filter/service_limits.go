package filter

// Limits enforced by Validate (F07 4.1, 04 9.7, RULE-11). Depth counts the filter object levels from the root (the root is level 1; each
// and/or element and each nested relation filter adds one). OPEN: the docs do not say whether the root counts; the stricter reading
// (it does) is used.
const (
	MaxDepth          = 6
	MaxComparators    = 50
	MaxBytes          = 64 * 1024
	MaxCombinatorSize = 50
	MaxInValues       = 200
	MaxInValuesCustom = 20
	MaxExists         = 8
	MaxToOneJoins     = 3
	MaxRelationDepth  = 4
	// MaxSearchLen is the 500 character cap of RULE-18 for the `search` key. Other strings are bounded only by MaxBytes.
	MaxSearchLen = 500
	// MaxDurationYears is the |duration| cap of F07 4.4; the full duration parse and resolution is F07-U03.
	MaxDurationYears = 100
)

// LimitsInfo is the limits object of the registry response.
type LimitsInfo struct {
	MaxDepth       int `json:"max_depth"`
	MaxComparators int `json:"max_comparators"`
	MaxBytes       int `json:"max_bytes"`
	MaxInValues    int `json:"max_in_values"`
	MaxInCustom    int `json:"max_in_values_custom"`
	MaxExists      int `json:"max_exists"`
	MaxJoins       int `json:"max_to_one_joins"`
	MaxRelDepth    int `json:"max_relation_depth"`
	MaxSearchLen   int `json:"max_search_len"`
}

// Limits returns the limits as served by the registry.
func Limits() LimitsInfo {
	return LimitsInfo{MaxDepth, MaxComparators, MaxBytes, MaxInValues, MaxInValuesCustom, MaxExists, MaxToOneJoins, MaxRelationDepth, MaxSearchLen}
}
