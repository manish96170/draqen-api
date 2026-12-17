package bootstrap

import (
	"context"
	"errors"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/cursorkey"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/ports/secretstore"
)

const (
	envCursorKey     = "CURSOR_KEY_REF"
	envCursorKeyPrev = "CURSOR_KEY_PREVIOUS_REFS"
)

// Modules are created before the App, so a module cannot be handed its cursor key as a field. It takes it in Register instead:
//
//	key := m.CursorKey
//	if len(key) == 0 {
//		key, _ = app.DeriveKey("cycles") // an error leaves it empty: the list answers 503 until the deployment provides the server key
//	}
//
// DeriveKey returns the key of purpose derived from the server key of sealed list cursors (HKDF; see cursorkey). A purpose is one list, for
// example "cycles". It fails when the App holds no server key.
func (a *App) DeriveKey(purpose string) ([]byte, error) {
	if a == nil || a.Cursors == nil {
		return nil, errors.New("bootstrap: no cursor server key")
	}
	return a.Cursors.DeriveKey(purpose)
}

func (s *Settings) parseCursorRefs(get func(string) string, ce *ConfigError) {
	check := func(name, ref string) {
		if _, err := secretstore.ParseRef(ref); err != nil {
			ce.bad("%s must be a secret store reference <scheme>://<path>", name)
		}
	}
	if s.CursorKeyRef = get(envCursorKey); s.CursorKeyRef != "" {
		check(envCursorKey, s.CursorKeyRef)
	}
	for _, r := range strings.Split(get(envCursorKeyPrev), ",") {
		if r = strings.TrimSpace(r); r != "" {
			check(envCursorKeyPrev, r)
			s.CursorKeyPrevRefs = append(s.CursorKeyPrevRefs, r)
		}
	}
	if s.CursorKeyRef == "" && len(s.CursorKeyPrevRefs) > 0 {
		ce.bad("%s needs %s", envCursorKeyPrev, envCursorKey)
	}
}

// loadCursorRing reads the root keys named by st from the secret store port. When CURSOR_KEY_REF is set, a missing, unreadable or short
// secret stops start-up (fail closed). When it is unset, start-up fails only if Options.RequireCursorKey is true; otherwise App.Cursors stays
// nil and DeriveKey errors, so a list that needs a cursor answers 503 until the deployment provides the key. Errors name the variable, never a value
// or a reference path.
func loadCursorRing(ctx context.Context, o Options, st Settings) (*cursorkey.Ring, error) {
	if st.Profile == db.ProfileMigrate {
		return nil, nil
	}
	if st.CursorKeyRef == "" {
		if o.RequireCursorKey && st.Profile != db.ProfileMigrate {
			return nil, &ConfigError{Missing: []string{envCursorKey}}
		}
		return nil, nil
	}
	store := o.CursorKeys
	if store == nil {
		store = ssmSecretStore{sec: o.Secrets}
	}
	read := func(name, ref string) ([]byte, error) {
		v, err := store.Get(ctx, ref)
		if err != nil {
			return nil, errors.New("bootstrap: cannot read the cursor key named by " + name + " (" + kindOf(err) + ")")
		}
		return v, nil
	}
	cur, err := read(envCursorKey, st.CursorKeyRef)
	if err != nil {
		return nil, err
	}
	defer zero(cur)
	var prev [][]byte
	for _, r := range st.CursorKeyPrevRefs {
		v, err := read(envCursorKeyPrev, r)
		if err != nil {
			return nil, err
		}
		defer zero(v)
		prev = append(prev, v)
	}
	ring, err := cursorkey.New(cur, prev...)
	if err != nil {
		return nil, errors.New("bootstrap: the cursor key is unusable: " + err.Error())
	}
	return ring, nil
}

func zero(b []byte) { clear(b) }
