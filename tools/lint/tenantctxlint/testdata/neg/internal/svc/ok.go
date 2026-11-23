package svc

import (
	"errors"
	"regexp"
)

var ErrGone = errors.New("svc: gone")

var idRE = regexp.MustCompile(`^[a-z]+$`)

var kinds = map[string]bool{"a": true, "b": false}

var registry = map[string]string{}

func RegisterKind(name, label string) { registry[name] = label }

func Lookup(k string) bool { return kinds[k] }
