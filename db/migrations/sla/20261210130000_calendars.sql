-- +module: sla
-- +phase: expand
-- Owner: F15 module (sla), written by F14 (F14-44, data-model 05 section 13 step 1)
-- calendars (4.2), calendar_hours (4.3), holidays (4.4) and sla_calendar_assignments (4.5). calendar_hours has the btree_gist exclusion constraint that forbids overlapping intervals of one
-- weekday of one calendar (4.3). id has no default (the service generates it); the tenant key UNIQUE (workspace_id, id) is on every table. Foreign keys are composite tenant keys; calendar_hours,
-- holidays and the assignments follow their calendar (ON DELETE CASCADE). The tables are internal data: the restrictive guard is in the rls file.
-- Grants (draqen_app only): SELECT, INSERT, UPDATE and DELETE on every table.
-- +goose Up
CREATE EXTENSION IF NOT EXISTS btree_gist;
CREATE TABLE calendars (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  name text NOT NULL,
  description text,
  time_zone text NOT NULL,
  is_24x7 boolean NOT NULL DEFAULT false,
  is_default boolean NOT NULL DEFAULT false,
  version int NOT NULL DEFAULT 1,
  archived_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (char_length(name) BETWEEN 1 AND 120),
  CHECK (version >= 1)
);
CREATE UNIQUE INDEX ux_calendars_default ON calendars (workspace_id) WHERE is_default AND archived_at IS NULL;
CREATE UNIQUE INDEX ux_calendars_name ON calendars (workspace_id, lower(name)) WHERE archived_at IS NULL;
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON calendars FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE calendar_hours (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  calendar_id uuid NOT NULL,
  weekday smallint NOT NULL,
  start_minute smallint NOT NULL,
  end_minute smallint NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (weekday BETWEEN 1 AND 7),
  CHECK (start_minute BETWEEN 0 AND 1439),
  CHECK (end_minute BETWEEN 1 AND 1440),
  CHECK (end_minute > start_minute),
  CONSTRAINT fk_calendar_hours_calendar_id FOREIGN KEY (workspace_id, calendar_id) REFERENCES calendars (workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX ix_calendar_hours_calendar_id_weekday_start_minute ON calendar_hours (calendar_id, weekday, start_minute);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON calendar_hours FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE calendar_hours ADD CONSTRAINT calendar_hours_no_overlap EXCLUDE USING gist (calendar_id WITH =, weekday WITH =, int4range(start_minute::int, end_minute::int) WITH &&);

CREATE TABLE holidays (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  calendar_id uuid NOT NULL,
  holiday_date date NOT NULL,
  name text NOT NULL,
  kind text NOT NULL DEFAULT 'closed',
  hours jsonb,
  source text NOT NULL DEFAULT 'manual',
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (kind IN ('closed', 'reduced')),
  CHECK (source IN ('manual', 'ics', 'preset')),
  CHECK ((kind = 'reduced') = (hours IS NOT NULL)),
  CONSTRAINT fk_holidays_calendar_id FOREIGN KEY (workspace_id, calendar_id) REFERENCES calendars (workspace_id, id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX ux_holidays_date ON holidays (calendar_id, holiday_date);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON holidays FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE sla_calendar_assignments (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  team_id uuid,
  calendar_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_sla_calendar_assignments_calendar_id FOREIGN KEY (workspace_id, calendar_id) REFERENCES calendars (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_sla_calendar_assignments_team_id FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id)
);
CREATE INDEX ix_sla_calendar_assignments_calendar_id ON sla_calendar_assignments (workspace_id, calendar_id);
CREATE UNIQUE INDEX ux_sla_calendar_assignments_team ON sla_calendar_assignments (workspace_id, team_id) NULLS NOT DISTINCT;
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON sla_calendar_assignments FOR EACH ROW EXECUTE FUNCTION set_updated_at();

REVOKE ALL ON calendars, calendar_hours, holidays, sla_calendar_assignments FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON calendars, calendar_hours, holidays, sla_calendar_assignments TO draqen_app;
