package aws

import (
	"bytes"
	"context"
	"encoding/csv"
	"sort"
	"strings"

	"github.com/aws/aws-sdk-go-v2/service/translate"
	"github.com/aws/aws-sdk-go-v2/service/translate/types"

	"github.com/manish96170/draqen-api/internal/translation/providers"
)

const (
	maxTerms     = 5000
	maxTermBytes = 200
	maxCSVBytes  = 1 << 20
)

// GlossaryRef builds the NativeGlossary.ID this adapter expects: "<source>:<target>:<name>". The providers
// interface carries no language pair, so the pair travels in the ID.
func GlossaryRef(source, target, name string) string { return source + ":" + target + ":" + name }

// SyncGlossary imports g.Pairs as a custom terminology (CSV, one direction, overwrite) and returns its name, which
// the caller stores and passes back as Request.NativeGlossaryID. A term holding a control character is rejected.
func (a *Adapter) SyncGlossary(ctx context.Context, g providers.NativeGlossary) (string, error) {
	parts := strings.SplitN(g.ID, ":", 3)
	if len(parts) != 3 || !termNameRe.MatchString(parts[2]) || len(g.Pairs) == 0 || len(g.Pairs) > maxTerms {
		return "", &Error{Class: providers.ErrUnsupported}
	}
	src, e1 := Code(parts[0])
	tgt, e2 := Code(parts[1])
	if e1 != nil || e2 != nil || src == tgt {
		return "", &Error{Class: providers.ErrBadLang}
	}
	data, err := toCSV(src, tgt, g.Pairs)
	if err != nil {
		return "", err
	}
	name := parts[2]
	cctx, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()
	_, err = a.api.ImportTerminology(cctx, &translate.ImportTerminologyInput{Name: &name, MergeStrategy: types.MergeStrategyOverwrite,
		TerminologyData: &types.TerminologyData{File: data, Format: types.TerminologyDataFormatCsv, Directionality: types.DirectionalityUni}})
	if err != nil {
		return "", mapError(ctx, err)
	}
	return name, nil
}

func toCSV(src, tgt string, pairs map[string]string) ([]byte, error) {
	keys := make([]string, 0, len(pairs))
	for k := range pairs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{src, tgt})
	for _, k := range keys {
		v := pairs[k]
		if !validTerm(k) || !validTerm(v) {
			return nil, &Error{Class: providers.ErrUnsupported}
		}
		_ = w.Write([]string{k, v})
	}
	w.Flush()
	if buf.Len() > maxCSVBytes {
		return nil, &Error{Class: providers.ErrTooLarge}
	}
	return buf.Bytes(), nil
}

func validTerm(s string) bool {
	if s == "" || len(s) > maxTermBytes {
		return false
	}
	for _, r := range s {
		if r < ' ' || r == 0x7f {
			return false
		}
	}
	return true
}
