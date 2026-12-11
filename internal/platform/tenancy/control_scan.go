package tenancy

import (
	"fmt"

	"github.com/jackc/pgx/v5"
)

// collect scans every row and closes rows. It lives beside control_store.go: the only place that reads a database.
func collect(rows pgx.Rows) ([]Placement, error) {
	defer rows.Close()
	var out []Placement
	for rows.Next() {
		var p Placement
		var tier, status string
		l := &p.Limits
		if err := rows.Scan(&p.WorkspaceID, &p.Slug, &p.DatabaseRef, &tier, &p.SchemaName, &p.DBRoleName, &p.Region, &p.Epoch, &status,
			&p.Ring, &p.Lane, &p.KMSMode, &p.KMSKeyRef, &p.S3Bucket, &p.S3Prefix, &p.S3Scope, &p.SchemaEpoch, &p.MigrationState,
			&l.RPS, &l.Burst, &l.MaxConcurrency, &l.JobsMaxRunning, &l.JobsPerMinute, &l.QueueWeight, &l.StrictConcurrency,
			&l.MaxUploadBytes, &l.MaxDBBytesSoft, &l.MaxDBBytesHard, &l.MaxStorageBytes, &l.KillSwitches); err != nil {
			return nil, fmt.Errorf("tenancy: control store scan: %w", err)
		}
		p.Tier, p.Status = Tier(tier), Status(status)
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("tenancy: control store: %w", err)
	}
	return out, nil
}
