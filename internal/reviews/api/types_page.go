package reviewsapi

// PageInfo mirrors common.yaml#/components/schemas/PageInfo (forward-only paging).
type PageInfo struct {
	HasNextPage     bool    `json:"has_next_page"`
	EndCursor       *string `json:"end_cursor"`
	HasPreviousPage *bool   `json:"has_previous_page,omitempty"`
	StartCursor     *string `json:"start_cursor,omitempty"`
	TotalCount      *int    `json:"total_count,omitempty"`
}

// ReviewMode, GroupBy and FileCategory are string enums of the contract.
type (
	ReviewMode   string
	GroupBy      string
	FileCategory string
)

// ReviewPreferencesPatch is any subset of ReviewPreferences plus expected_version (additionalProperties: true).
type ReviewPreferencesPatch map[string]any
