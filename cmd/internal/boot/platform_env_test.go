package boot

import "testing"

func TestCheckPlatformEnv(t *testing.T) {
	good := [][4]string{{}, {"2026-12-28T00:00:00Z", "1.2.3", "https://push.example.test", "wss://c.example.test/x"}}
	for _, g := range good {
		if err := checkPlatformEnv(g[0], g[1], g[2], g[3]); err != nil {
			t.Errorf("%v: %v", g, err)
		}
	}
	bad := [][4]string{{"yesterday", "", "", ""}, {"", "v1", "", ""}, {"", "", "http://p.example.test", ""}, {"", "", "", "https://u:p@c.example.test"}, {"", "", "https://", ""}}
	for _, b := range bad {
		if err := checkPlatformEnv(b[0], b[1], b[2], b[3]); err == nil {
			t.Errorf("accepted %v", b)
		}
	}
}
