package main

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// LoadWeights reads "<package path relative to the module> <seconds>" rows; blank lines and # lines are skipped.
func LoadWeights(path string) (map[string]float64, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := map[string]float64{}
	sc := bufio.NewScanner(f)
	for line := 1; sc.Scan(); line++ {
		t := strings.TrimSpace(sc.Text())
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		fields := strings.Fields(t)
		if len(fields) != 2 {
			return nil, fmt.Errorf("%s:%d: want \"<package> <seconds>\"", path, line)
		}
		w, err := strconv.ParseFloat(fields[1], 64)
		if err != nil || w < 0 {
			return nil, fmt.Errorf("%s:%d: bad seconds %q", path, line, fields[1])
		}
		if _, dup := out[fields[0]]; dup {
			return nil, fmt.Errorf("%s:%d: duplicate package %s", path, line, fields[0])
		}
		out[fields[0]] = w
	}
	return out, sc.Err()
}
