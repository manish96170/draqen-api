package filter

// CustomFields is the port to the custom field definitions of the workspace (03, F03 `fields.Defs`). F07 sees only what Validate
// needs: whether a key is a live definition, its type and whether the viewer may read it (`field.<key>.view`). A nil port means no
// custom field exists, so every `custom_fields.<key>` is an unknown field.
type CustomFields interface {
	Lookup(key string) (CustomDef, bool)
}

// CustomDef is one live custom field definition. Type is one of text, url, number, date, checkbox, select, multiselect, multiuser,
// user, issue_ref (03). Viewable is false when the viewer lacks `field.<key>.view`.
type CustomDef struct {
	Type     string
	Viewable bool
	Archived bool
}
