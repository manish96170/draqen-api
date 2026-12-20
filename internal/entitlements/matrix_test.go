package entitlements_test

import (
	"encoding/json"

	"github.com/manish96170/draqen-api/internal/entitlements"
)

// seedMatrix is the plan matrix of the platform seed (20260101000310) for the keys the tests use, plus the non-public plan internal.
func seedMatrix() entitlements.Matrix {
	m := entitlements.Matrix{
		Plans: []entitlements.Plan{
			{Key: "internal", Rank: 5, Public: false}, {Key: "enterprise", Rank: 4, Public: true}, {Key: "free", Rank: 1, Public: true},
			{Key: "plus", Rank: 3, Public: true}, {Key: "pro", Rank: 2, Public: true},
		},
		Values: map[string]map[string]json.RawMessage{"free": {}, "pro": {}, "plus": {}, "enterprise": {}, "internal": {}},
	}
	for key, v := range seedRows {
		for i, p := range []string{"free", "pro", "plus", "enterprise", "internal"} {
			m.Values[p][key] = raw(v[i])
		}
	}
	return m
}

var seedRows = map[string][5]string{
	"core": {"true", "true", "true", "true", "true"}, "admin_roles": {"true", "true", "true", "true", "true"},
	"rules": {"true", "true", "true", "true", "true"}, "gates": {"true", "true", "true", "true", "true"},
	"members_all_admin": {"true", "false", "false", "false", "false"},
	"private_teams":     {"false", "false", "true", "true", "true"}, "team_owners": {"false", "false", "true", "true", "true"},
	"custom_roles": {"false", "false", "true", "true", "true"}, "groups": {"false", "false", "true", "true", "true"},
	"guest_access": {"false", "false", "true", "true", "true"}, "security_levels": {"false", "false", "true", "true", "true"},
	"customers": {"false", "false", "true", "true", "true"}, "service_desk": {"false", "false", "true", "true", "true"},
	"sla": {"false", "false", "true", "true", "true"}, "loops": {"false", "false", "false", "true", "true"},
	"docs.collab": {"false", "false", "false", "true", "true"},
	"teams.max":   {"2", "5", "null", "null", "null"}, "issues.max": {"250", "null", "null", "null", "null"},
	"sub_teams.max_depth": {"0", "0", "1", "5", "5"}, "upload.max_bytes": {"10485760", "26214400", "26214400", "26214400", "104857600"},
	"test.unbounded": {"null", "null", "null", "null", "null"},
}
