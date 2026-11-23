package migrate

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
)

// Checksum is the sha256 of the file bytes (F00 section 3: never edit merged files).
func Checksum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func itoa(v int64) string { return strconv.FormatInt(v, 10) }

// verifyApplied compares every applied record with its file: missing file, other name or phase, or other checksum aborts.
func verifyApplied(files map[Dep]File, applied []Record) error {
	for _, r := range applied {
		f, ok := files[Dep{r.Module, r.Version}]
		switch {
		case !ok:
			return fmt.Errorf("%w: %s@%d", ErrMissingFile, r.Module, r.Version)
		case f.Checksum != r.Checksum || f.Name != r.Name || f.Phase != r.Phase:
			return &ChecksumError{Module: r.Module, Version: r.Version, Want: r.Checksum, Got: f.Checksum, NameChange: f.Name != r.Name}
		}
	}
	return nil
}
