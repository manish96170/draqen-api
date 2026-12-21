//go:build dbtest

package category_test

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/kb/category"
)

func TestMoveAndDeleteTakeAnOptionalVersion(t *testing.T) {
	ws := wsID("optver")
	r := newRig(t, ws)
	c := r.create(t, ws, "Opt", nil)
	if _, err := r.svc.Move(r.ctx, actor(ws), category.MoveInput{ID: c.ID, ExpectedVersion: 7}); code(err) != "conflict" {
		t.Fatalf("stale move: %v", err)
	}
	if _, err := r.svc.Move(r.ctx, actor(ws), category.MoveInput{ID: c.ID, ExpectedVersion: -1}); code(err) != "invalid" {
		t.Fatalf("negative move: %v", err)
	}
	if err := r.svc.Delete(r.ctx, actor(ws), category.DeleteInput{ID: c.ID, ExpectedVersion: 7}); code(err) != "conflict" {
		t.Fatalf("stale delete: %v", err)
	}
	if err := r.svc.Delete(r.ctx, actor(ws), category.DeleteInput{ID: c.ID, ExpectedVersion: -2}); code(err) != "invalid" {
		t.Fatalf("negative delete: %v", err)
	}
	if _, err := r.svc.Move(r.ctx, actor(ws), category.MoveInput{ID: c.ID}); err != nil {
		t.Fatalf("move without a version (optional in the contract): %v", err)
	}
	if err := r.svc.Delete(r.ctx, actor(ws), category.DeleteInput{ID: c.ID}); err != nil {
		t.Fatalf("delete without a version: %v", err)
	}
}

func TestUpdateVersionIsRequired(t *testing.T) {
	ws := wsID("reqver")
	r := newRig(t, ws)
	c := r.create(t, ws, "Req", nil)
	for _, v := range []int{0, -1} {
		if _, err := r.svc.Update(r.ctx, actor(ws), category.UpdateInput{ID: c.ID, ExpectedVersion: v, Name: ptr("x")}); code(err) != "required" {
			t.Fatalf("version %d: %v", v, err)
		}
	}
}
