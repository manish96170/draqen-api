package main

import (
	"bytes"
	"fmt"
)

func emitPermissions(b *bytes.Buffer, ps []Permission) {
	b.WriteString("// RegistryPermissions lists module-owned atoms sorted by atom.\nvar RegistryPermissions = []RegistryPermission{\n")
	for _, p := range ps {
		fmt.Fprintf(b, "\t{%q, %q, %q, %q},\n", p.Module, p.Atom, p.Entitlement, p.Src)
	}
	b.WriteString("}\n\n")
}
