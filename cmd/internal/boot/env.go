package boot

import (
	"slices"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// ownerDSNPrefix covers DB_MIGRATE_DSN and its _SSM and _SECRET_ARN forms: the owner credential only the migrate profile and the one-shot
// MIGRATE_ON_BOOT step may read.
const ownerDSNPrefix = "DB_MIGRATE_DSN"

// ownerKeys are the process variables MigrateOnBoot reads once and then removes.
var ownerKeys = []string{ownerDSNPrefix, ownerDSNPrefix + "_SSM", ownerDSNPrefix + "_SECRET_ARN"}

// Denied reports whether a runtime must never read k: the owner DSN and the libpq credential variables.
func Denied(k string) bool {
	return strings.HasPrefix(k, ownerDSNPrefix) || slices.Contains(db.LibpqCredentialKeys, k)
}

// RuntimeLookup is the one environment view a runtime sees: every profile except migrate gets a lookup that never returns the owner DSN or a libpq credential.
// (Config loading rejects the variables outright; this is the second layer for code that reads the environment directly.)
func RuntimeLookup(l bootstrap.Lookup, p bootstrap.Profile) bootstrap.Lookup {
	if p == db.ProfileMigrate || l == nil {
		return l
	}
	return func(k string) (string, bool) {
		if Denied(k) {
			return "", false
		}
		return l(k)
	}
}

// RuntimeGetenv is RuntimeLookup for the getenv a binary hands to its run function.
func RuntimeGetenv(getenv func(string) string, p bootstrap.Profile) func(string) string {
	if p == db.ProfileMigrate {
		return getenv
	}
	return func(k string) string {
		if Denied(k) {
			return ""
		}
		return getenv(k)
	}
}
