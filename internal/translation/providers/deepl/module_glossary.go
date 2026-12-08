package deepl

import (
	"context"
	"regexp"
	"sort"
	"strings"

	"github.com/manish96170/draqen-api/internal/translation/providers"
)

const (
	maxGlossaryEntries = 5000
	maxGlossaryBytes   = 1 << 20
)

var nameRe = regexp.MustCompile(`^[A-Za-z0-9 ._-]{1,100}$`)

// GlossaryRef builds the NativeGlossary.ID this adapter expects: "<source>:<target>:<name>". The providers
// interface carries no language pair, so the pair travels in the ID.
func GlossaryRef(source, target, name string) string { return source + ":" + target + ":" + name }

type glossaryReq struct {
	Name          string `json:"name"`
	SourceLang    string `json:"source_lang"`
	TargetLang    string `json:"target_lang"`
	Entries       string `json:"entries"`
	EntriesFormat string `json:"entries_format"`
}

// SyncGlossary creates a DeepL glossary from g.Pairs and returns its glossary_id. Pairs go out as TSV sorted by
// term; a term or translation holding a tab or line break is rejected (it would add or split entries). DeepL
// glossaries are immutable: a changed glossary is a new one, and the caller replaces the stored id.
func (a *Adapter) SyncGlossary(ctx context.Context, g providers.NativeGlossary) (string, error) {
	parts := strings.SplitN(g.ID, ":", 3)
	if len(parts) != 3 || !nameRe.MatchString(parts[2]) || len(g.Pairs) == 0 || len(g.Pairs) > maxGlossaryEntries {
		return "", &Error{Class: providers.ErrUnsupported}
	}
	src, e1 := glossaryLang(parts[0])
	tgt, e2 := glossaryLang(parts[1])
	if e1 != nil || e2 != nil {
		return "", &Error{Class: providers.ErrBadLang}
	}
	tsv, err := toTSV(g.Pairs)
	if err != nil {
		return "", err
	}
	var out struct {
		ID string `json:"glossary_id"`
	}
	req := glossaryReq{Name: parts[2], SourceLang: src, TargetLang: tgt, Entries: tsv, EntriesFormat: "tsv"}
	if err := a.do(ctx, "POST", "/v2/glossaries", req, &out); err != nil {
		return "", err
	}
	if !glossaryIDRe.MatchString(out.ID) {
		return "", &Error{Class: errBadResponse}
	}
	return out.ID, nil
}

func glossaryLang(tag string) (string, error) {
	c, err := SourceCode(tag)
	return strings.ToLower(c), err
}

func toTSV(pairs map[string]string) (string, error) {
	keys := make([]string, 0, len(pairs))
	for k := range pairs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var sb strings.Builder
	for _, k := range keys {
		v := pairs[k]
		if k == "" || v == "" || strings.ContainsAny(k+v, "\t\r\n") {
			return "", &Error{Class: providers.ErrUnsupported}
		}
		sb.WriteString(k + "\t" + v + "\n")
	}
	if sb.Len() > maxGlossaryBytes {
		return "", &Error{Class: providers.ErrTooLarge}
	}
	return sb.String(), nil
}
