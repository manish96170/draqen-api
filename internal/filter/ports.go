package filter

import "context"

// CustomFields is the port to the custom field definitions of the workspace (03, F03 `fields.Defs`). F07 sees only what Validate
// needs: whether a key is a live definition, its type and whether the viewer may read it (`field.<key>.view`). A nil port means no
// custom field exists, so every `custom_fields.<key>` is an unknown field.
type CustomFields interface {
	Lookup(key string) (CustomDef, bool)
}

// CustomFieldDefs is the port the registry endpoint reads custom field definitions through (F06 fields.Defs, not merged yet). List
// returns the definitions of the entity (issue or project) that the viewer may see (`field.<key>.view`); the adapter does the permission
// check, so nothing it returns is hidden from the viewer. BuildRegistry still drops archived definitions and every definition for a
// customer or guest (Validate refuses custom fields for them).
type CustomFieldDefs interface {
	List(ctx context.Context, e Entity) ([]CustomFieldInfo, error)
}

// CustomFieldInfo is one viewable definition: key (custom_field_defs.key), type (see CustomDef), the option keys of select and
// multiselect fields, and the archived flag.
type CustomFieldInfo struct {
	Key      string
	Type     string
	Options  []string
	Archived bool
}

// NoCustomFields is the default adapter: no definitions, so the registry lists the built-in keys only. It cannot leak.
type NoCustomFields struct{}

// List returns nothing.
func (NoCustomFields) List(context.Context, Entity) ([]CustomFieldInfo, error) { return nil, nil }

// CustomDef is one live custom field definition. Type is one of text, url, number, date, checkbox, select, multiselect, multiuser,
// user, issue_ref (03). Viewable is false when the viewer lacks `field.<key>.view`.
type CustomDef struct {
	Type     string
	Viewable bool
	Archived bool
}
