// Package deepl is the DeepL adapter of the translation provider layer (F24-06). It implements providers.Translator
// over the DeepL v2 API: /translate with tag_handling=xml for the F24 placeholders, native glossaries
// (/glossaries), /languages and /usage.
//
// The free or pro endpoint is chosen from the API key (a key ending in ":fx" is a free key) unless Config.Plan says
// otherwise. All HTTP goes through the Doer the caller supplies (the F20 safehttp client in production). Segment text
// and the key are never put in a URL, a log line or an error string: errors carry the status and the class only.
// HTTP 456 (quota exceeded) is providers.ErrQuota.
package deepl
