package sortkey

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
)

type vectorFile struct {
	Version  int    `json:"version"`
	Alphabet string `json:"alphabet"`
	MaxLen   int    `json:"maxLen"`
	Rebalanc int    `json:"rebalanceLen"`
	MaxN     int    `json:"maxN"`
	Between  []struct {
		Lo, Hi, Want, Error string
	} `json:"between"`
	BetweenN []struct {
		Lo, Hi string
		N      int
		Want   []string
		Error  string
	} `json:"betweenN"`
	Errors []struct {
		Op, Lo, Hi, Error string
		N                 int
	} `json:"errors"`
	TooLong struct {
		Lo, Hi  string
		FirstAt int `json:"firstErrorAtInsert"`
	} `json:"sameNeighbourTooLong"`
	Valid []struct {
		Key  string
		Want bool
	} `json:"valid"`
}

func loadVectors(t testing.TB) vectorFile {
	t.Helper()
	raw, err := os.ReadFile("vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v vectorFile
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func errCode(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrOrder):
		return "order"
	case errors.Is(err, ErrAlphabet):
		return "alphabet"
	case errors.Is(err, ErrTooLong):
		return "too_long"
	case errors.Is(err, ErrCount):
		return "count"
	}
	return err.Error()
}

func TestVectorsHeader(t *testing.T) {
	v := loadVectors(t)
	if v.Version != 1 || v.Alphabet != Alphabet || v.MaxLen != MaxLen || v.Rebalanc != RebalanceLen || v.MaxN != MaxN {
		t.Fatalf("vectors header does not match the package constants: %+v", v)
	}
}

func TestVectorsBetween(t *testing.T) {
	for _, c := range loadVectors(t).Between {
		got, err := TryBetween(c.Lo, c.Hi)
		if errCode(err) != c.Error || got != c.Want {
			t.Errorf("TryBetween(%q,%q) = %q,%v want %q,%q", c.Lo, c.Hi, got, err, c.Want, c.Error)
		}
	}
}

func TestVectorsBetweenN(t *testing.T) {
	for _, c := range loadVectors(t).BetweenN {
		got, err := TryBetweenN(c.Lo, c.Hi, c.N)
		if errCode(err) != c.Error || strings.Join(got, ",") != strings.Join(c.Want, ",") || len(got) != len(c.Want) {
			t.Errorf("TryBetweenN(%q,%q,%d) = %v,%v want %v,%q", c.Lo, c.Hi, c.N, got, err, c.Want, c.Error)
		}
	}
}

func TestVectorsErrors(t *testing.T) {
	for _, c := range loadVectors(t).Errors {
		var err error
		if c.Op == "between" {
			_, err = TryBetween(c.Lo, c.Hi)
		} else {
			_, err = TryBetweenN(c.Lo, c.Hi, c.N)
		}
		if errCode(err) != c.Error {
			t.Errorf("%s(%q,%q,%d) error %v want %q", c.Op, c.Lo, c.Hi, c.N, err, c.Error)
		}
	}
}

func TestVectorsValid(t *testing.T) {
	for _, c := range loadVectors(t).Valid {
		if Valid(c.Key) != c.Want {
			t.Errorf("Valid(%q) want %v", c.Key, c.Want)
		}
	}
}
