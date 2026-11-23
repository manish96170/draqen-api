package main

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

const refPrefix = "#/components/schemas/"

func schemaName(media any) string {
	m, _ := media.(map[string]any)
	s, _ := m["schema"].(map[string]any)
	ref, _ := s["$ref"].(string)
	return strings.TrimPrefix(ref, refPrefix)
}

func firstJSON(content any) string {
	c, _ := content.(map[string]any)
	keys := make([]string, 0, len(c))
	for k := range c {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if n := schemaName(c[k]); n != "" {
			return n
		}
	}
	return ""
}

// schemas returns the request schema name and "status:Name,..." for the responses, sorted.
func schemas(op map[string]any) (string, string) {
	body, _ := op["requestBody"].(map[string]any)
	req := firstJSON(body["content"])
	resps, _ := op["responses"].(map[string]any)
	var parts []string
	for status, v := range resps {
		r, _ := v.(map[string]any)
		if n := firstJSON(r["content"]); n != "" {
			parts = append(parts, fmt.Sprintf("%s:%s", status, n))
		}
	}
	sort.Strings(parts)
	return req, strings.Join(parts, ",")
}

// parseBytes reads x-body-limit: an integer or a string such as 64KiB or 2MiB.
func parseBytes(v any) (int64, error) {
	if n, ok := v.(int); ok && n > 0 {
		return int64(n), nil
	}
	s, ok := v.(string)
	if ok {
		for suf, mult := range map[string]int64{"KiB": 1 << 10, "MiB": 1 << 20, "B": 1} {
			if num, cut := strings.CutSuffix(s, suf); cut {
				if n, err := strconv.ParseInt(num, 10, 64); err == nil && n > 0 {
					return n * mult, nil
				}
			}
		}
	}
	return defaultBodyLimit, fmt.Errorf("x-body-limit must be a positive integer or N, NKiB, NMiB (got %v)", v)
}
