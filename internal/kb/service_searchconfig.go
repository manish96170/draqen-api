package kb

import "strings"

// SearchConfigFor maps an article language to the Postgres text search configuration stored in kb_articles.search_config (F13 8.5):
// en*, es*, fr, de, it, pt*, nl, sv, ru; anything else (CJK included) is `simple`.
func SearchConfigFor(lang string) string {
	l := strings.ToLower(strings.ReplaceAll(lang, "_", "-"))
	base, _, _ := strings.Cut(l, "-")
	switch base {
	case "en":
		return "english"
	case "es":
		return "spanish"
	case "pt":
		return "portuguese"
	case "fr":
		return "french"
	case "de":
		return "german"
	case "it":
		return "italian"
	case "nl":
		return "dutch"
	case "sv":
		return "swedish"
	case "ru":
		return "russian"
	}
	return "simple"
}
