package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/router"
)

func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case float64:
		return n, true
	}
	return 0, false
}

// parseCost reads x-cost {base, per_item, item_param, includes}.
func parseCost(v any) (router.CostSpec, error) {
	m, ok := v.(map[string]any)
	if !ok {
		return router.CostSpec{}, fmt.Errorf("x-cost must be a mapping")
	}
	var c router.CostSpec
	for k, val := range m {
		switch k {
		case "base", "per_item":
			f, ok := toFloat(val)
			if !ok || f < 0 {
				return c, fmt.Errorf("x-cost.%s must be a number >= 0", k)
			}
			if k == "base" {
				c.Base = f
			} else {
				c.PerItem = f
			}
		case "item_param":
			s, ok := val.(string)
			if !ok {
				return c, fmt.Errorf("x-cost.item_param must be a string")
			}
			c.ItemParam = s
		case "includes":
			inc, ok := val.(map[string]any)
			if !ok {
				return c, fmt.Errorf("x-cost.includes must be a mapping of name to integer")
			}
			c.Includes = map[string]int{}
			for n, x := range inc {
				i, ok := x.(int)
				if !ok {
					return c, fmt.Errorf("x-cost.includes.%s must be an integer", n)
				}
				c.Includes[n] = i
			}
		default:
			return c, fmt.Errorf("x-cost has unknown key %q", k)
		}
	}
	return c, nil
}

// parseRateCost reads the x-rate-cost alias: an integer (base) or "param*N" (per item).
func parseRateCost(v any) (router.CostSpec, error) {
	if f, ok := toFloat(v); ok {
		if f < 0 || math.IsNaN(f) || math.IsInf(f, 0) {
			return router.CostSpec{}, fmt.Errorf("x-rate-cost must be a finite number >= 0")
		}
		return router.CostSpec{Base: f}, nil
	}
	s, ok := v.(string)
	if !ok {
		return router.CostSpec{}, fmt.Errorf("x-rate-cost must be a number or \"param*N\"")
	}
	name, mult, found := strings.Cut(s, "*")
	n, err := strconv.ParseFloat(mult, 64)
	if !found || name == "" || err != nil || n < 0 || math.IsNaN(n) || math.IsInf(n, 0) {
		return router.CostSpec{}, fmt.Errorf("x-rate-cost %q is not \"param*N\"", s)
	}
	return router.CostSpec{PerItem: n, ItemParam: name}, nil
}
