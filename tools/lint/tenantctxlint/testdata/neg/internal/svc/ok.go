package svc

import "errors"

var ErrNotFound = errors.New("not found")

var kinds = map[string]int{"a": 1}

func Kind(n string) int { return kinds[n] }
