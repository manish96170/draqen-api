package migrate

import "context"

// BootstrapSQL creates the runner's own table before the first migration (F00 section 3, "Migration ordering note").
// The file db/migrations/platform/20260101000000_schema.sql repeats it with IF NOT EXISTS; a test keeps both equal.
const BootstrapSQL = `CREATE SCHEMA IF NOT EXISTS platform;
CREATE TABLE IF NOT EXISTS platform.schema_migrations (
  module text NOT NULL,
  version bigint NOT NULL,
  name text NOT NULL,
  phase text NOT NULL CHECK (phase IN ('expand','contract')),
  checksum text NOT NULL,
  release text NOT NULL,
  applied_at timestamptz NOT NULL DEFAULT now(),
  duration_ms int NOT NULL,
  dirty boolean NOT NULL DEFAULT false,
  PRIMARY KEY (module, version)
)`

// Bootstrap creates the schema and platform.schema_migrations when they are missing.
func (s *PgStore) Bootstrap(ctx context.Context) error {
	_, err := s.c.Exec(ctx, BootstrapSQL)
	return err
}
