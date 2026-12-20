package apperr

import (
	"encoding/json"
	"math"
)

// Policy carries the injected per-instance rendering choices; the zero value is the default (entitlement_required stays 403). It holds no
// global state, so two instances with different settings render side by side. The router builds one from instance config
// api.entitlement_status (402 or 403) and passes it in router.Deps.
type Policy struct{ EntitlementStatus int }

type fieldJSON struct {
	Path       string `json:"path"`
	Message    string `json:"message"`
	Code       string `json:"code"`
	MessageKey string `json:"message_key,omitempty"`
}

type problemJSON struct {
	Type       string         `json:"type"`
	Code       Code           `json:"code"`
	Message    string         `json:"message"`
	Status     int            `json:"status"`
	RequestID  string         `json:"request_id"`
	Fields     []fieldJSON    `json:"fields,omitempty"`
	Extensions map[string]any `json:"extensions,omitempty"`
}

// Render renders application/problem+json; only Render may rewrite the status of entitlement_required, from Policy.
// Internal errors and unknown 5xx statuses are generic: no fields, no extensions, no cause. lang is accepted for the localisation
// catalogue (F00 later); today every message falls back to English.
func (p Policy) Render(e *Error, requestID string, lang string) (status int, body []byte) {
	if e == nil {
		e = New(CodeInternal, "")
	}
	status = e.Status
	if status == 0 {
		status = New(e.Code, "").Status
	}
	if e.Code == CodeEntitlementRequired && !e.fixedStatus && (p.EntitlementStatus == 402 || p.EntitlementStatus == 403) {
		status = p.EntitlementStatus
	}
	pj := problemJSON{Type: "https://draqen.dev/errors/" + string(e.Code), Code: e.Code, Message: e.Message, Status: status, RequestID: requestID}
	if e.Code == CodeInternal || status == 500 {
		pj.Message = New(CodeInternal, "").Message
	} else {
		for _, f := range e.Fields {
			pj.Fields = append(pj.Fields, fieldJSON(f))
		}
		pj.Extensions = e.Extensions
		if e.Retry > 0 {
			ext := map[string]any{"retry_after_s": int(math.Ceil(e.Retry.Seconds()))}
			for k, v := range e.Extensions {
				ext[k] = v
			}
			pj.Extensions = ext
		}
	}
	body, err := json.Marshal(pj)
	if err != nil {
		pj.Extensions = nil
		pj.Fields = nil
		body, _ = json.Marshal(pj)
	}
	return status, body
}

// Problem renders with the zero Policy (403 for entitlement_required).
func Problem(e *Error, requestID string, lang string) (status int, body []byte) {
	return Policy{}.Render(e, requestID, lang)
}

// WithFixedStatus marks e so Policy.Render keeps e.Status instead of the configured api.entitlement_status. The entitlements package sets it on
// a denial no plan change can fix (an override or the licence decided it), where the explicit 403 must survive an instance configured to 402.
func (e *Error) WithFixedStatus() *Error {
	e.fixedStatus = true
	return e
}
