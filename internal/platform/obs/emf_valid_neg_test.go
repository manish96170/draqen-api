package obs

import (
	"strings"
	"testing"
)

const emfOK = `{"_aws":{"Timestamp":1767323045006,"CloudWatchMetrics":[{"Namespace":"Draqen/dev","Dimensions":[["d"]],"Metrics":[{"Name":"m","Unit":"Count"}]}]},"m":1,"d":"x"}`

func TestValidEMFAcceptsAndRejects(t *testing.T) {
	if err := ValidEMF([]byte(emfOK), t0); err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"empty":             `{}`,
		"timestamp seconds": strings.Replace(emfOK, "1767323045006", "1767323045", 1),
		"timestamp float":   strings.Replace(emfOK, "1767323045006", "1767323045006.5", 1),
		"timestamp string":  strings.Replace(emfOK, "1767323045006", `"1767323045006"`, 1),
		"timestamp old":     strings.Replace(emfOK, "1767323045006", "1760000000000", 1),
		"timestamp future":  strings.Replace(emfOK, "1767323045006", "1767340000000", 1),
		"bad unit":          strings.Replace(emfOK, `"Count"`, `"Furlongs"`, 1),
		"unit not string":   strings.Replace(emfOK, `"Count"`, `5`, 1),
		"bad resolution":    strings.Replace(emfOK, `"Unit":"Count"`, `"Unit":"Count","StorageResolution":5`, 1),
		"namespace number":  strings.Replace(emfOK, `"Draqen/dev"`, `7`, 1),
		"dims not arrays":   strings.Replace(emfOK, `[["d"]]`, `["d"]`, 1),
		"dims not strings":  strings.Replace(emfOK, `[["d"]]`, `[[1]]`, 1),
		"empty dim set":     strings.Replace(emfOK, `[["d"]]`, `[]`, 1),
		"dim value number":  strings.Replace(emfOK, `"d":"x"`, `"d":3`, 1),
		"dim missing":       strings.Replace(emfOK, `,"d":"x"`, ``, 1),
		"metric string":     strings.Replace(emfOK, `"m":1`, `"m":"1"`, 1),
		"metric missing":    strings.Replace(emfOK, `"m":1,`, ``, 1),
		"metric no name":    strings.Replace(emfOK, `"Name":"m",`, ``, 1),
		"directives object": `{"_aws":{"Timestamp":1767323045006,"CloudWatchMetrics":{}}}`,
	}
	for name, c := range cases {
		if ValidEMF([]byte(c), t0) == nil {
			t.Errorf("%s accepted: %s", name, c)
		}
	}
}

func TestValidEMFTooMany(t *testing.T) {
	ms := strings.Repeat(`{"Name":"m"},`, 101)
	line := strings.Replace(emfOK, `{"Name":"m","Unit":"Count"}`, ms[:len(ms)-1], 1)
	if ValidEMF([]byte(line), t0) == nil {
		t.Error("101 metrics accepted")
	}
}
