package customers

import (
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

type fields []apperr.FieldError

func (f *fields) add(path, code, msg string) {
	*f = append(*f, apperr.FieldError{Path: path, Code: code, Message: msg})
}

func (f fields) err() error {
	if len(f) == 0 {
		return nil
	}
	e := apperr.Validation(f...)
	e.Status = 422
	return e
}

var currencyRE = regexp.MustCompile(`^[A-Z]{3}$`)

func (f *fields) name(v string) string {
	v = strings.TrimSpace(v)
	switch n := utf8.RuneCountInString(v); {
	case n < 1:
		f.add("name", "required", "Required.")
	case n > MaxNameLen:
		f.add("name", "too_long", "At most 200 characters.")
	}
	return v
}

func (f *fields) status(path, v string, create bool) {
	switch v {
	case StatusProspect, StatusActive, StatusChurned:
	default:
		f.add(path, "invalid", "One of prospect, active, churned (archived goes through archive).")
	}
}

func (f *fields) slug(v string) {
	if !ValidSlug(v) {
		f.add("slug", "invalid", "Lower-case letters, digits and hyphens, at most 80.")
	}
}

func (f *fields) website(v *string) {
	if v == nil {
		return
	}
	u, err := url.Parse(*v)
	if len(*v) > MaxURLLen || err != nil || u.Scheme != "https" || u.Host == "" {
		f.add("website_url", "invalid", "An https URL of at most 2000 characters.")
	}
}

func (f *fields) text(path string, v *string, max int) {
	if v != nil && utf8.RuneCountInString(*v) > max {
		f.add(path, "too_long", "Too long.")
	}
}

func (f *fields) date(path string, v *string) {
	if v == nil {
		return
	}
	if _, err := time.Parse("2006-01-02", *v); err != nil {
		f.add(path, "invalid", "A date, yyyy-mm-dd.")
	}
}

// money is RULE-3: arr_cents and currency are both set or both null, the currency is an upper-case ISO 4217 code, ARR is not negative.
func (f *fields) money(arr *int64, ccy *string) {
	if (arr == nil) != (ccy == nil) {
		f.add("arr_cents", CodeARRCurrencyPair, "arr_cents and currency are set together or both null.")
		return
	}
	if arr != nil && *arr < 0 {
		f.add("arr_cents", "invalid", "Not negative.")
	}
	if ccy != nil && !KnownCurrency(*ccy) {
		f.add("currency", "invalid", "A known ISO 4217 code.")
	}
}

func (f *fields) period(start, end *string) {
	if start != nil && end != nil && *end < *start {
		f.add("contract_end", "invalid", "Not before contract_start.")
	}
}

// ValidateCreate checks and normalizes a create (name trimmed, slug lower-case).
func ValidateCreate(in CreateInput) (CreateInput, error) {
	var f fields
	in.Name = f.name(in.Name)
	if in.Status == "" {
		in.Status = StatusActive
	}
	f.status("status", in.Status, true)
	if in.Slug != "" {
		in.Slug = strings.ToLower(in.Slug)
		f.slug(in.Slug)
	}
	f.website(in.WebsiteURL)
	f.text("contract_plan", in.ContractPlan, MaxPlanLen)
	f.date("contract_start", in.ContractStart)
	f.date("contract_end", in.ContractEnd)
	f.period(in.ContractStart, in.ContractEnd)
	f.money(in.ARRCents, in.Currency)
	return in, f.err()
}

// ValidateUpdate checks and normalizes a patch. expected_version, when present, must be at least 1 (RULE-7: the contract makes it optional).
func ValidateUpdate(in UpdateInput) (UpdateInput, error) {
	var f fields
	if in.Ref == "" || len(in.Ref) > 255 {
		f.add("customer_id", "invalid", "A uuid or a slug.")
	}
	if in.ExpectedVersion != nil && *in.ExpectedVersion < 1 {
		f.add("expected_version", "invalid", "At least 1.")
	}
	if in.Name != nil {
		n := f.name(*in.Name)
		in.Name = &n
	}
	if in.Slug != nil {
		sl := strings.ToLower(*in.Slug)
		f.slug(sl)
		in.Slug = &sl
	}
	if in.Status != nil {
		f.status("status", *in.Status, false)
	}
	f.website(in.WebsiteURL.Val)
	f.text("contract_plan", in.ContractPlan.Val, MaxPlanLen)
	f.date("contract_start", in.ContractStart.Val)
	f.date("contract_end", in.ContractEnd.Val)
	return in, f.err()
}

// financialPatchPaths are the financial fields a patch writes (RULE-3).
func financialPatchPaths(in UpdateInput) (p []string) {
	for _, f := range []struct {
		n   string
		set bool
	}{{"arr_cents", in.ARRCents.Set}, {"currency", in.Currency.Set}, {"contract_plan", in.ContractPlan.Set},
		{"contract_start", in.ContractStart.Set}, {"contract_end", in.ContractEnd.Set}} {
		if f.set {
			p = append(p, f.n)
		}
	}
	return p
}
