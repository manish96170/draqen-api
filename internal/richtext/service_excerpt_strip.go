package richtext

// stripPrivate returns copies of blocks without mention and issueLink nodes (labels are per viewer, RULE-5).
func stripPrivate(blocks []map[string]any) []map[string]any {
	out := make([]map[string]any, len(blocks))
	for i, b := range blocks {
		out[i] = stripNode(b)
	}
	return out
}

func stripNode(n map[string]any) map[string]any {
	raw, has := n["content"].([]any)
	if !has {
		return n
	}
	c := make(map[string]any, len(n))
	for k, v := range n {
		c[k] = v
	}
	kids := make([]any, 0, len(raw))
	for _, k := range raw {
		m := asMap(k)
		if m["type"] == "mention" || m["type"] == "issueLink" {
			continue
		}
		kids = append(kids, stripNode(m))
	}
	if len(kids) == 0 {
		delete(c, "content")
	} else {
		c["content"] = kids
	}
	return c
}
