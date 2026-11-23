package router_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestAuthTenancyCases(t *testing.T) {
	var cases []authCase
	cases = append(cases, authCases()...)
	cases = append(cases, realmCases()...)
	cases = append(cases, errorCases()...)
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFix()
			if c.setup != nil {
				c.setup(f)
			}
			w := call(f.handler(t), c.method, c.path, c.token, c.ws)
			body := w.Body.String()
			if w.Code != c.want {
				t.Fatalf("status %d want %d: %s", w.Code, c.want, body)
			}
			if strings.Contains(body, "SECRET-MARKER") || strings.Contains(body, "secret-reason") {
				t.Errorf("leak in %s", body)
			}
			if c.reason != "" && !strings.Contains(body, `"reason":"`+c.reason+`"`) {
				t.Errorf("want reason %s in %s", c.reason, body)
			}
			if c.code != "" && !strings.Contains(body, `"code":"`+c.code+`"`) {
				t.Errorf("want code %s in %s", c.code, body)
			}
			if c.want != 200 && f.seen != nil {
				t.Errorf("handler ran on %d", c.want)
			}
		})
	}
}

func TestGoldenProblems(t *testing.T) {
	f := newFix()
	h := f.handler(t)
	goldenU09(t, "auth_401", call(h, "GET", "/v1/things", "", "").Body.Bytes())
	goldenU09(t, "auth_403_mismatch", call(h, "GET", "/v1/things", "key-a", wsC.String()).Body.Bytes())
	goldenU09(t, "auth_403_suspended", call(h, "GET", "/v1/things", "key-b", "").Body.Bytes())
}

func TestActorFilled(t *testing.T) {
	f := newFix()
	h := f.handler(t)
	call(h, "GET", "/v1/things", "session-a", "")
	a := f.seen
	if a == nil || a.WorkspaceID != wsA || a.UserID != u1 || a.MemberType != "internal" || a.ActorType != "user" || a.IsInstanceAdmin {
		t.Fatalf("session actor %+v", a)
	}
	call(h, "GET", "/v1/things", "key-a", "")
	if a = f.seen; a.ActorType != "api_key" || a.ActorID == u1 || a.ActorID == uuid.Nil {
		t.Fatalf("key actor %+v", a)
	}
	call(h, "GET", "/v1/admin", "inst", "alpha")
	if a = f.seen; a.WorkspaceID != uuid.Nil || !a.IsInstanceAdmin || a.MemberType != "" {
		t.Fatalf("instance actor %+v", a)
	}
	call(h, "GET", "/v1/things", "viewas", "")
	if f.seen.ViewAsID == uuid.Nil {
		t.Fatalf("view-as lost: %+v", f.seen)
	}
}

func TestMismatchBeforeAnyQuery(t *testing.T) {
	f := newFix()
	call(f.handler(t), "GET", "/v1/things", "key-a", wsC.String())
	if n := f.ws.Calls(); n != 1 {
		t.Fatalf("resolver called %d times, want one (the credential's own workspace, never the header)", n)
	}
}

func TestAuthenticatorRequest(t *testing.T) {
	f := newFix()
	call(f.handler(t), "GET", "/v1/things", "key-a", "alpha")
	cs := f.authn.Calls()
	if len(cs) != 1 || cs[0].OperationID != "listThings" || cs[0].Authorization != "key-a" || cs[0].WorkspaceHint != "alpha" || cs[0].Mode != "bearer" {
		t.Fatalf("calls %+v", cs)
	}
	if n := len(newFix().authn.Calls()); n != 0 {
		t.Fatal(n)
	}
	f = newFix()
	call(f.handler(t), "GET", "/v1/health", "", "")
	call(f.handler(t), "GET", "/v1/things", "", "")
	if len(f.authn.Calls()) != 0 {
		t.Fatal("authenticator called for public or credential-less request")
	}
}

func TestViewAsHook(t *testing.T) {
	f := newFix()
	var got uuid.UUID
	f.opts.ViewAsBlocked = func(_ context.Context, id uuid.UUID) error { got = id; return nil }
	call(f.handler(t), "POST", "/v1/things", "viewas", "")
	if got == uuid.Nil {
		t.Fatal("hook not called")
	}
	got = uuid.Nil
	call(f.handler(t), "GET", "/v1/things", "viewas", "")
	if got != uuid.Nil {
		t.Fatal("hook called on read")
	}
}
