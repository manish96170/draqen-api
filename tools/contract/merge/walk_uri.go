package merge

import "strings"

// uriFields are the fields that hold a URI which a reader could take for a pointer into this document. Link operationRef and
// discriminator.mapping are followed as references (walkEdges); Server and OAuth URLs and the schema identifiers $id and $schema are
// not read as document pointers.
var uriFields = map[pos][]string{
	kExample:      {"externalValue"},
	kExternalDocs: {"url"},
	kInfo:         {"termsOfService"},
	kContact:      {"url"},
	kLicense:      {"url"},
}

// checkLocalURIs rejects a URI field that starts with # (a fragment of this document): the target would not be tracked, so the
// public file could keep a pointer to something it dropped. Absolute and relative URLs are left alone.
func checkLocalURIs(doc map[string]any, c *collector) {
	walk(doc, kRoot, "", func(k pos, m map[string]any, loc string) bool {
		for _, f := range uriFields[k] {
			if s, ok := m[f].(string); ok && strings.HasPrefix(strings.TrimSpace(s), "#") {
				c.add(CodeRefUnsupported, "%s at %s is a local reference (%s); only absolute or relative URLs are supported there", f, loc, s)
			}
		}
		return true
	})
}
