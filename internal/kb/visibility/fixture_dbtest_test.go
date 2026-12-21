//go:build dbtest

package visibility_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func TestMain(m *testing.M) { testkit.Main(m) }

func id(name string) uuid.UUID { return uuid.NewSHA1(uuid.NameSpaceOID, []byte("kb04/"+name)) }

// cat flags: deleted, archived. The chain fixtures bypass the service checks: cD1..cD4 is a 4-level chain (the depth column keeps the
// allowed maximum 3) and cCycA/cCycB become a cycle by an UPDATE after the inserts.
type cat struct{ name, parent, audience, flags string }

type art struct{ name, cat, audience, status string }

var cats = []cat{
	{"cPub", "", "public", ""},
	{"cCust", "", "customers", ""},
	{"cScoped", "", "customers", ""},
	{"cTier", "", "customers", ""},
	{"cInt", "", "internal", ""},
	{"cChild", "cScoped", "customers", ""},
	{"cPubUnderInt", "cInt", "public", ""},
	{"cDeleted", "", "public", "deleted"},
	{"cArch", "", "public", "archived"},
	{"cGrand", "cChild", "customers", ""},
	{"cD1", "", "public", ""},
	{"cD2", "cD1", "public", ""},
	{"cD3", "cD2", "public", ""},
	{"cD4", "cD3", "public", ""},
	{"cCycA", "", "public", ""},
	{"cCycB", "cCycA", "public", ""},
	{"cScopedMix", "", "customers", ""},
}

var arts = []art{
	{"pub", "cPub", "public", "published"},
	{"pubScoped", "cPub", "public", "published"},
	{"cust", "cPub", "customers", "published"},
	{"custC1", "cPub", "customers", "published"},
	{"custT1", "cPub", "customers", "published"},
	{"mix", "cPub", "customers", "published"},
	{"inCust", "cCust", "customers", "published"},
	{"wider", "cCust", "public", "published"}, // audience wider than its category: hidden from every external viewer (RULE-4, fail closed)
	{"inScoped", "cScoped", "customers", "published"},
	{"inChild", "cChild", "customers", "published"},
	{"inGrand", "cGrand", "customers", "published"},
	{"inTier", "cTier", "customers", "published"},
	{"inMixCat", "cScopedMix", "customers", "published"},
	{"int", "cInt", "internal", "published"},
	{"intInPub", "cPub", "internal", "published"},
	{"pubUnderInt", "cPubUnderInt", "public", "published"},
	{"inDeletedCat", "cDeleted", "public", "published"},
	{"inArchCat", "cArch", "public", "published"},
	{"inD3", "cD3", "public", "published"},
	{"inD4", "cD4", "public", "published"},
	{"inCycle", "cCycB", "public", "published"},
	{"custUncat", "", "customers", "published"},
	{"intUncat", "", "internal", "published"},
	{"draft", "cPub", "public", "draft"},
	{"inReview", "cPub", "public", "in_review"},
	{"archived", "cPub", "public", "archived"},
	{"deleted", "cPub", "public", "deleted"},
}

// scopes: target name, target type, scope type, scope id name. Article scopes only matter for audience=customers rows.
var scopes = [][4]string{
	{"pubScoped", "article", "customer", "C1"}, {"custC1", "article", "customer", "C1"}, {"custT1", "article", "tier", "T1"},
	{"mix", "article", "customer", "C3"}, {"mix", "article", "tier", "T3"},
	{"cScoped", "category", "customer", "C1"}, {"cTier", "category", "tier", "T1"}, {"cGrand", "category", "tier", "T2"},
	{"cScopedMix", "category", "customer", "C3"}, {"cScopedMix", "category", "tier", "T3"},
}
