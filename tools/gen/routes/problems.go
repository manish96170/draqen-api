package main

import (
	"fmt"
	"sort"
)

// Problems collects generator diagnostics. Errors fail the run, warnings are printed.
type Problems struct {
	Errors   []string
	Warnings []string
}

func (p *Problems) errf(loc, format string, a ...any) {
	p.Errors = append(p.Errors, loc+": "+fmt.Sprintf(format, a...))
}

func (p *Problems) warnf(loc, format string, a ...any) {
	p.Warnings = append(p.Warnings, loc+": "+fmt.Sprintf(format, a...))
}

func (p *Problems) sorted() {
	sort.Strings(p.Errors)
	sort.Strings(p.Warnings)
}
