package authz

import (
	"encoding/json"

	"github.com/google/uuid"
)

// layers runs 01 4.2 steps 1 to 5; it returns (decision, true) when a step ended the resolution.
func (r *run) layers() (Decision, error) {
	if d, stop, err := r.gates(); stop || err != nil {
		return d, err
	}
	if d, stop := r.ceiling(); stop {
		return d, nil
	}
	if d, stop := r.credential(); stop {
		return d, nil
	}
	var d Decision
	var err error
	if r.info.Baseline {
		r.step("4.baseline")
		d = Decision{Allow: true, Reason: "ok", Matched: []Match{{Source: "baseline"}}}
	} else {
		d, err = r.grants()
	}
	if err != nil || !d.Allow || r.actor.ViewAsID == uuid.Nil {
		return d, err
	}
	return r.viewAsIntersect(d)
}

// gates are steps 1 (membership, user, workspace), 2 (entitlement) and 2b (setting gate).
func (r *run) gates() (Decision, bool, error) {
	r.step("1.gate")
	now := r.e.d.Clock.Now()
	a := r.as
	if a.Status != "active" || a.UserStatus != "active" || (a.ExpiresAt != nil && !now.Before(*a.ExpiresAt)) {
		return r.deny("user_suspended"), true, nil
	}
	if r.ws.status != "active" {
		return r.deny("workspace_inactive"), true, nil
	}
	if k := r.info.Entitlement; k != "" {
		r.step("2.entitlement")
		if !r.e.d.Entitlements.Has(r.ctx, r.actor.WorkspaceID, k) {
			d := r.deny("entitlement_required")
			d.Feature = k
			return d, true, nil
		}
	}
	if k := r.info.SettingGate; k != "" {
		r.step("2b.setting_gate")
		on, err := r.settingOn(k)
		if err != nil {
			return Decision{}, true, err
		}
		if !on {
			d := r.deny("setting_disabled")
			d.Setting = k
			return d, true, nil
		}
	}
	return Decision{}, false, nil
}

func (r *run) settingOn(key string) (bool, error) {
	v, err := r.e.d.Settings.Resolve(r.ctx, r.ti.Q, r.actor.WorkspaceID, settingsKey(key), settingsCtx(r.res.TeamID, r.actor.UserID))
	if err != nil {
		return false, err
	}
	var on bool
	if json.Unmarshal(v.Value, &on) != nil {
		return false, nil
	}
	return on, nil
}
