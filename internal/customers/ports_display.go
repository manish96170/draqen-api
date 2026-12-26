package customers

import (
	"context"
	"sync"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// DisplayState is the display settings at one scope: Own holds the values set at exactly that scope, Effective every key resolved (team > workspace >
// default) with its source. Version is the settings version (0 before the first write).
type DisplayState struct {
	Own       map[string]any
	Effective map[string]DisplayValue
	Version   int
}

// DisplaySettingsPort reads and writes the display settings (the registry rows of lane A are not seeded yet, so the production adapter is not wired: a nil port
// makes both calls fail with ErrNoDisplaySettings). team is nil for the workspace scope.
type DisplaySettingsPort interface {
	// LoadDisplay reads the state; lock takes the settings rows FOR UPDATE (the writer).
	LoadDisplay(ctx context.Context, q db.Querier, ws uuid.UUID, team *uuid.UUID, lock bool) (DisplayState, error)
	// SaveDisplay sets the keys of set at the scope (a nil value clears the key) and returns the new settings version: strictly increasing, never reused.
	SaveDisplay(ctx context.Context, tx db.Tx, ws uuid.UUID, team *uuid.UUID, set map[string]any) (int, error)
}

// DisplayEmitter stages customer.visibility_changed for the workspace and team scope. The catalogue orders that event by customer (C) and Emit refuses an event
// without a customer id (QD-7, lane A), so no emitter is wired by default and the write path emits nothing but its audit row.
type DisplayEmitter func(ctx context.Context, tx db.Tx, ch DisplayChange) error

// MemDisplaySettings is the in-memory DisplaySettingsPort (the fake until the registry rows exist). It ignores transactions.
type MemDisplaySettings struct {
	mu      sync.Mutex
	ws      map[uuid.UUID]map[string]any
	team    map[uuid.UUID]map[string]any
	version int
}

var displayDefaults = map[string]any{KeyVisibilityMode: "org", KeyHideLabelID: nil, KeyShowAssignee: "team", KeyShowLabels: false, KeyShowComponents: false,
	KeyShowSLADue: false, KeyShowPriority: true, KeyShowIssueType: true}

func copyMap(m map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		out[k] = v
	}
	return out
}

func (f *MemDisplaySettings) LoadDisplay(_ context.Context, _ db.Querier, ws uuid.UUID, team *uuid.UUID, _ bool) (DisplayState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	st := DisplayState{Own: map[string]any{}, Effective: map[string]DisplayValue{}, Version: f.version}
	w, t := f.ws[ws], map[string]any(nil)
	if team != nil {
		t = f.team[*team]
		st.Own = copyMap(t)
	} else {
		st.Own = copyMap(w)
	}
	for k, d := range displayDefaults {
		st.Effective[k] = DisplayValue{Value: d, Source: SourceDefault}
		if v, ok := w[k]; ok {
			st.Effective[k] = DisplayValue{Value: v, Source: DisplaySourceWS}
		}
		if v, ok := t[k]; ok && team != nil && k != KeyVisibilityMode && k != KeyHideLabelID {
			st.Effective[k] = DisplayValue{Value: v, Source: DisplaySourceTeam}
		}
	}
	return st, nil
}

func (f *MemDisplaySettings) SaveDisplay(_ context.Context, _ db.Tx, ws uuid.UUID, team *uuid.UUID, set map[string]any) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.ws == nil {
		f.ws, f.team = map[uuid.UUID]map[string]any{}, map[uuid.UUID]map[string]any{}
	}
	target := f.ws
	id := ws
	if team != nil {
		target, id = f.team, *team
	}
	if target[id] == nil {
		target[id] = map[string]any{}
	}
	for k, v := range set {
		if v == nil {
			delete(target[id], k)
		} else {
			target[id][k] = v
		}
	}
	f.version++
	return f.version, nil
}

var _ DisplaySettingsPort = (*MemDisplaySettings)(nil)
