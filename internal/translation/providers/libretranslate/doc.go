// Package libretranslate is the LibreTranslate adapter of the translation provider layer (F24-06). It implements
// providers.Translator over the LibreTranslate HTTP API (/translate, /detect, /languages).
//
// All HTTP goes through the Doer the caller supplies, which in production is the F20 safehttp client (https only, SSRF
// guard, bounded redirects and size). The adapter never builds a client of its own. Segment text and the API key are
// never put in a URL, a log line or an error string: errors carry the status and the class only.
package libretranslate
