package router

import (
	"context"
	"testing"
)

// The serving gate: an idempotent mutation that reaches guardMW without IdempotencyMW's proof is denied and the handler never runs.
func TestGuardDeniesIdempotentRouteWithoutProof(t *testing.T) {
	ran := false
	h := guardMW(Deps{})(func(context.Context, *Request) (*Response, error) { ran = true; return NoContent(), nil })
	rt := &Route{Method: "POST", Pattern: "/v1/x", OperationID: "x", Auth: "public", Idempotent: true}
	mk := func() *Request {
		r := newRequest("POST", "/v1/x", nil)
		return &Request{Request: r, Route: rt, Meta: newMeta(r, nil)}
	}
	resp, _ := h(context.Background(), mk())
	if ran || resp == nil || resp.Status != 500 {
		t.Fatalf("ran=%v resp=%+v", ran, resp)
	}
	if _, err := h(context.WithValue(context.Background(), idemProofKey{}, true), mk()); err != nil || !ran {
		t.Fatalf("with the proof the handler runs: %v ran=%v", err, ran)
	}
}
