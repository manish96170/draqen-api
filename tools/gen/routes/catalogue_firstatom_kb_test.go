package main

// F13 (kb.yaml): the operations whose permission text lists several atoms keep the first one in x-permissions and the others in a comment.
// The atoms are alternatives (ANY of) or depend on a query or body value; the handlers check them. Same open convention as issues.yaml and identity.yaml
// (PASTE-LOG/kb.md).
func init() {
	for _, op := range []string{
		"listKbArticles", "getKbArticle", "updateKbArticle", "listKbVersions", "getKbVersion", "diffKbVersions",
		"listKbTranslations", "prepareKbInsert", "searchKb",
	} {
		firstAtomOnly[op] = true
	}
}
