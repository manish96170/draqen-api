package main

import (
	"bytes"
	"fmt"
)

func emitSettings(b *bytes.Buffer, ss []Setting) {
	b.WriteString("// RegistrySettings lists setting definitions sorted by key.\nvar RegistrySettings = []RegistrySetting{\n")
	for _, s := range ss {
		fmt.Fprintf(b, "\t{%q, %q, %q, %q, %q, %q, %#v, %q, %q, %q, %q, %q, %q, %q, %t, %t, %t, %q},\n",
			s.Module, s.Key, s.Category, s.ValueType, s.JSONSchema, s.Default, s.Scopes,
			s.InheritGroup, s.Writer, s.FeatureKey, s.MinPlan, s.InstanceMax, s.SinceVersion,
			s.DeprecatedAt, s.Lockable, s.AffectsAuthz, s.IsSensitive, s.Src)
	}
	b.WriteString("}\n\n")
}
