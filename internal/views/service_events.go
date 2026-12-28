package views

import "context"

const (
	EventCreated         = "view.created"
	EventUpdated         = "view.updated"
	EventDeleted         = "view.deleted"
	EventRestored        = "view.restored"
	EventVersionRestored = "view.version_restored"
	RateCostCRUD         = 1
)

type noopEmitter struct{}

func (noopEmitter) Emit(context.Context, Emitted) error { return nil }

func created(v View) Emitted { return viewEvent(EventCreated, v, nil, 0, auditForCreate(v)) }

func updated(v View, changed []string, versionID int, audit *Audit) Emitted {
	return viewEvent(EventUpdated, v, changed, versionID, audit)
}

func deleted(v View) Emitted { return viewEvent(EventDeleted, v, nil, 0, auditForDelete(v)) }

func restored(v View) Emitted { return viewEvent(EventRestored, v, nil, 0, auditLog(EventRestored)) }

func versionRestored(v View, versionID int) Emitted {
	return viewEvent(EventVersionRestored, v, nil, versionID, auditLog(EventVersionRestored))
}

func viewEvent(typ string, v View, changed []string, versionID int, audit *Audit) Emitted {
	return Emitted{Type: typ, View: v, Changed: append([]string(nil), changed...), VersionID: versionID, Private: v.Scope == ScopePersonal, Audit: audit}
}

func auditForCreate(v View) *Audit {
	if v.Scope == ScopePersonal {
		return nil
	}
	return auditLog(EventCreated)
}

func auditForDelete(v View) *Audit {
	if v.Scope == ScopePersonal {
		return nil
	}
	return auditLog(EventDeleted)
}

func auditLog(action string) *Audit {
	return &Audit{Action: action, Level: "log", Outcome: "success", Category: "data"}
}

func (s *Service) emitAfterCommit(ctx context.Context, event Emitted) error {
	return s.emit.Emit(ctx, event)
}
