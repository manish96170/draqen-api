package sortkey

import (
	"bufio"
	"encoding/json"
	"math/rand"
	"os"
	"strconv"
	"testing"
)

// pairRow is one line of the cross-language file: inputs plus the output (or error code) of Between and BetweenN.
type pairRow struct {
	Lo    string   `json:"lo"`
	Hi    string   `json:"hi"`
	N     int      `json:"n"`
	Want  string   `json:"want"`
	Err   string   `json:"error"`
	WantN []string `json:"wantN"`
	ErrN  string   `json:"errorN"`
}

func compute(lo, hi string, n int) pairRow {
	k, err := TryBetween(lo, hi)
	keys, errN := TryBetweenN(lo, hi, n)
	return pairRow{Lo: lo, Hi: hi, N: n, Want: k, Err: errCode(err), WantN: keys, ErrN: errCode(errN)}
}

// TestEmitPairs writes SORTKEY_EMIT_PAIRS=<file> with SORTKEY_PAIRS=<count> (default 100000) JSON lines for the TS twin.
func TestEmitPairs(t *testing.T) {
	path := os.Getenv("SORTKEY_EMIT_PAIRS")
	if path == "" {
		t.Skip("set SORTKEY_EMIT_PAIRS=<file> to emit cross-language pairs")
	}
	count := 100000
	if s := os.Getenv("SORTKEY_PAIRS"); s != "" {
		count, _ = strconv.Atoi(s)
	}
	f, err := os.Create(path) //nolint:gosec
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	w := bufio.NewWriter(f)
	enc := json.NewEncoder(w)
	r := rand.New(rand.NewSource(20260101)) //nolint:gosec
	for i := 0; i < count; i++ {
		lo, hi := randKey(r), randKey(r)
		if lo > hi && hi != "" {
			lo, hi = hi, lo
		}
		if r.Intn(8) == 0 {
			hi = ""
		}
		if err := enc.Encode(compute(lo, hi, r.Intn(30))); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
}

// TestVerifyPairs checks a file in the same shape (for example written by the TS twin) against this package.
func TestVerifyPairs(t *testing.T) {
	path := os.Getenv("SORTKEY_VERIFY_PAIRS")
	if path == "" {
		t.Skip("set SORTKEY_VERIFY_PAIRS=<file> to verify pairs written by another implementation")
	}
	f, err := os.Open(path) //nolint:gosec
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	rows := 0
	for sc.Scan() {
		var row pairRow
		if err := json.Unmarshal(sc.Bytes(), &row); err != nil {
			t.Fatal(err)
		}
		got := compute(row.Lo, row.Hi, row.N)
		if got.Want != row.Want || got.Err != row.Err || got.ErrN != row.ErrN || len(got.WantN) != len(row.WantN) {
			t.Fatalf("line %d: %+v differs from %+v", rows+1, row, got)
		}
		for i := range got.WantN {
			if got.WantN[i] != row.WantN[i] {
				t.Fatalf("line %d: BetweenN differs at %d", rows+1, i)
			}
		}
		rows++
	}
	if rows == 0 {
		t.Fatal("no rows")
	}
}
