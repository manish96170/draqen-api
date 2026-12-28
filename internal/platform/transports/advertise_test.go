package transports

import (
	"encoding/json"
	"testing"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestDefaultAdvertisesNone(t *testing.T) {
	c, err := FromEnv(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	got := Advertise(c, URLs{Push: "https://push.example.test", Collab: "https://collab.example.test"})
	if got != (Transports{Push: "none", Collab: "none"}) {
		t.Fatalf("got %+v", got)
	}
	b, _ := json.Marshal(got)
	if string(b) != `{"push":"none","collab":"none"}` {
		t.Fatalf("json %s", b)
	}
}

func TestOnAdvertisesTransportAndURL(t *testing.T) {
	c, err := FromEnv(env(map[string]string{EnvCollab: "apigw", EnvPush: "sse"}))
	if err != nil {
		t.Fatal(err)
	}
	got := Advertise(c, URLs{Push: "https://p", Collab: "https://c"})
	want := Transports{Push: "sse", PushURL: "https://p", Collab: "apigw", CollabURL: "https://c"}
	if got != want {
		t.Fatalf("got %+v want %+v", got, want)
	}
	only, _ := FromEnv(env(map[string]string{EnvPush: "ws"}))
	if g := Advertise(only, URLs{Push: "https://p", Collab: "https://c"}); g.Collab != "none" || g.CollabURL != "" || g.Push != "ws" {
		t.Fatalf("got %+v", g)
	}
}

func TestFromEnvValidates(t *testing.T) {
	for _, m := range []map[string]string{
		{EnvCollab: "ws"}, {EnvPush: "apigw"}, {EnvCollab: "on"}, {EnvPush: "container"},
	} {
		if _, err := FromEnv(env(m)); err == nil {
			t.Errorf("%v accepted", m)
		}
	}
	for _, v := range []string{"", "off"} {
		c, err := FromEnv(env(map[string]string{EnvCollab: v, EnvPush: v}))
		if err != nil || c.Collab != "off" || c.Push != "off" {
			t.Errorf("%q: %+v %v", v, c, err)
		}
	}
}
