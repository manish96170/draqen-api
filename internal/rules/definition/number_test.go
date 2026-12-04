package definition

import "testing"

func TestOpaqueNumbersAnyMagnitude(t *testing.T) {
	for _, n := range []string{"1e309", "-1e309", "1E-400", "123456789012345678901234567890.5", "0.1", "-0", "1e0", "100000e-5"} {
		accepted(t, head+`[],"layout":{"x":`+n+`}}`)
		if _, err := Hash([]byte(`{"x":` + n + `}`)); err != nil {
			t.Fatalf("%s: Hash %v", n, err)
		}
	}
	for _, n := range []string{"1e100001", "1e-100001", "1e99999999999999999999"} {
		if _, err := Decode([]byte(head + `[],"layout":{"x":` + n + `}}`)); err == nil {
			t.Errorf("%s: exponent bound not enforced", n)
		}
	}
}

func TestEqualNumbersHashEqual(t *testing.T) {
	groups := [][]string{{"1", "1.0", "1e0", "10e-1", "0.1e1", "1.000"}, {"300", "3e2", "300.0", "0.3e3"}, {"0", "-0", "0.0", "0e5"}, {"25e-1", "2.5", "2.50"}}
	for _, g := range groups {
		var want string
		for i, n := range g {
			h, err := Hash([]byte(`{"n":` + n + `}`))
			if err != nil {
				t.Fatal(err)
			}
			if i == 0 {
				want = h
			} else if h != want {
				t.Errorf("%s and %s are the same number but hash differently", g[0], n)
			}
		}
	}
	if a, _ := Hash([]byte(`{"n":1}`)); a == mustHash(t, `{"n":10}`) {
		t.Fatal("1 and 10 collide")
	}
}

func mustHash(t *testing.T, s string) string {
	h, err := Hash([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return h
}
