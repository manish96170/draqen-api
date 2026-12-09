package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestCanonicalExtensionsAccepted(t *testing.T) {
	for _, body := range []string{
		`x-internal: true`, `x-draqen-paginated: true`, `x-draqen-filter: IssueFilter`,
		`x-draqen-stability: beta`, `x-draqen-module: m`, `x-alias-of: otherOp`, `x-age: v1`,
		`x-cost: {base: 2, per_item: 1, item_param: first}`,
		"deprecated: true\n      x-draqen-deprecated: {since: v1}",
	} {
		if _, p := parseOne(t, body); len(p.Errors) > 0 || len(p.Warnings) > 0 {
			t.Errorf("%s: %+v", body, p)
		}
	}
}

func TestRenamedAndRejectedExtensionsFail(t *testing.T) {
	for body, want := range map[string]string{
		`x-permission: a.read`:                  "renamed",
		`x-rate-cost: 5`:                        "renamed",
		`x-deprecated: true`:                    "renamed",
		`x-rate-limit: 10 per session per hour`: "R2-O5",
		`x-rate-limit-cost: 5`:                  "unknown extension",
		`x-mystery: 1`:                          "unknown extension",
	} {
		if _, p := parseOne(t, body); !hasMsg(p.Errors, want) {
			t.Errorf("%s: errors %v", body, p.Errors)
		}
	}
}

func TestNewExtensionShapes(t *testing.T) {
	for _, body := range []string{`x-internal: "yes"`, `x-age: 3`, `x-draqen-paginated: {style: cursor}`, `x-draqen-paginated: "true"`, `x-draqen-filter: {fields: [a]}`, `x-draqen-filter: true`, `x-alias-of: ""`, `x-draqen-stability: [a]`, `deprecated: true`, `x-draqen-deprecated: {since: v1}`} {
		if _, p := parseOne(t, body); len(p.Errors) == 0 {
			t.Errorf("%s accepted", body)
		}
	}
}

func TestEntitlementRequiredOnEveryOperation(t *testing.T) {
	doc := "paths:\n  /a:\n    get:\n      operationId: a\n      x-permissions: [a.read]\n"
	p := &Problems{}
	parseDoc("t.yaml", []byte(doc), "/v1", p)
	if !hasMsg(p.Errors, "x-entitlement") {
		t.Errorf("errors: %v", p.Errors)
	}
}

func TestFragmentsUseOnlyCanonicalNames(t *testing.T) {
	files, _ := filepath.Glob("../../../contract/*.yaml")
	if len(files) == 0 {
		t.Fatal("no fragments found")
	}
	// Not preceded by "/" or a word character: the media type application/x-www-form-urlencoded is not an extension.
	re := regexp.MustCompile(`(?:^|[^/\w-])(x-[a-z][a-z0-9-]*)`)
	extra := map[string]bool{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, sub := range re.FindAllStringSubmatch(string(b), -1) {
			name := sub[1]
			if _, old := renamed[name]; old || strings.HasPrefix(name, "x-rate-limit") {
				t.Errorf("%s uses %s", filepath.Base(f), name)
			} else if !knownExt[name] && !extra[name] {
				t.Errorf("%s uses unlisted %s", filepath.Base(f), name)
			}
		}
	}
}

func TestDeprecatedOperationNeedsMetadata(t *testing.T) {
	_, p := parseOne(t, "deprecated: true")
	if !hasMsg(p.Errors, "needs x-draqen-deprecated") {
		t.Errorf("%v", p.Errors)
	}
}
