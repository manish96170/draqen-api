package main

import (
	"bytes"
	"fmt"
)

func emitEvents(b *bytes.Buffer, ds []EventDecl) {
	b.WriteString("// RegistryEvents lists event declarations sorted by type, role, module.\nvar RegistryEvents = []RegistryEvent{\n")
	for _, d := range ds {
		fmt.Fprintf(b, "\t{%q, %q, %q, %q},\n", d.Module, d.Type, d.Role, d.Src)
	}
	b.WriteString("}\n")
}
