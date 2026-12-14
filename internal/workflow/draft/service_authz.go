package draft

import (
	"context"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// Per-op atoms of patchWorkflowDraft (F06 4.1): workflow.edit for every op, plus one conditional atom by op class. The contract lists the
// always-required atom; the conditional ones are checked here so no caller can reach the ops without them.
func (s *Service) authorize(ctx context.Context, actor reqctx.Actor, ops []Op) error {
	var trans, gate, sla bool
	for _, o := range ops {
		switch {
		case strings.HasPrefix(o.Op, "transition."), strings.HasPrefix(o.Op, "acl."):
			trans = true
		case strings.HasPrefix(o.Op, "gate."):
			gate = true
		case o.Op == OpStatusSLAPause:
			sla = true
		}
	}
	if err := s.authz.Require(ctx, actor, "workflow.edit", authz.Scope{}, false); err != nil {
		return err
	}
	if trans {
		if err := s.authz.Require(ctx, actor, "workflow.transitions.edit", authz.Scope{}, false); err != nil {
			return err
		}
	}
	if gate {
		if err := s.authz.Require(ctx, actor, "gate.manage", authz.Scope{}, false); err != nil {
			return err
		}
	}
	if sla {
		return s.authz.Require(ctx, actor, "sla.policy.manage", authz.Scope{}, false)
	}
	return nil
}
