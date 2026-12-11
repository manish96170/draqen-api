-- +module: desk
-- +phase: expand
-- Owner: F16 module (desk) (F14-44, data-model 05 section 13 step 8)
-- csat_survey_templates (5.6), csat_surveys (5.7) and csat_responses (5.8). csat_surveys.delivery_email_message_id is an inline foreign key (the email module runs first). csat_surveys has two columns the
-- data model text names and its table does not list: template_version (the template version copied at send, 5.7) and lease_until (the lease of desk.claim_due_csat; no other column can serve as a lease).
-- The responses are append-only (immutable, section 8): a deleted survey removes its response (ON DELETE CASCADE). Grants (draqen_app only): SELECT, INSERT, UPDATE and DELETE, except csat_responses (SELECT, INSERT).
-- +goose Up
CREATE TABLE csat_survey_templates (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  name text NOT NULL,
  team_id uuid,
  is_default boolean NOT NULL DEFAULT false,
  scale_max smallint NOT NULL DEFAULT 5,
  question jsonb NOT NULL,
  comment_prompt jsonb,
  thanks_message jsonb,
  allow_comment boolean NOT NULL DEFAULT true,
  comment_required_below smallint,
  deliver_email boolean NOT NULL DEFAULT true,
  deliver_in_ticket boolean NOT NULL DEFAULT true,
  expires_after_days smallint NOT NULL DEFAULT 14,
  email_template_key text NOT NULL DEFAULT 'csat_request',
  version int NOT NULL DEFAULT 1,
  archived_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (scale_max = 5),
  CHECK (expires_after_days > 0),
  CHECK (deliver_email OR deliver_in_ticket),
  CHECK (comment_required_below BETWEEN 1 AND 5),
  CHECK (version >= 1),
  CHECK (jsonb_typeof(question) = 'object'),
  CONSTRAINT fk_csat_survey_templates_team_id FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id)
);
CREATE INDEX ix_csat_survey_templates_team_id ON csat_survey_templates (workspace_id, team_id) WHERE archived_at is null;
CREATE UNIQUE INDEX ux_csat_survey_templates_default ON csat_survey_templates (workspace_id, team_id) NULLS NOT DISTINCT WHERE is_default AND archived_at IS NULL;
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON csat_survey_templates FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE csat_surveys (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  issue_id uuid NOT NULL,
  template_id uuid NOT NULL,
  template_version int NOT NULL DEFAULT 1,
  team_id uuid NOT NULL,
  customer_id uuid,
  recipient_user_id uuid,
  recipient_email citext,
  agent_id uuid,
  language_code text NOT NULL,
  state text NOT NULL DEFAULT 'scheduled',
  skip_reason text,
  scheduled_at timestamptz NOT NULL,
  sent_at timestamptz,
  answered_at timestamptz,
  expires_at timestamptz NOT NULL,
  token_hash bytea NOT NULL,
  delivery_email_message_id uuid,
  in_ticket_shown_at timestamptz,
  lease_until timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (state IN ('scheduled', 'sent', 'answered', 'expired', 'cancelled', 'skipped')),
  CHECK (skip_reason IN ('disabled', 'opted_out', 'recent', 'reopened', 'no_recipient', 'suppressed_address', 'excluded_label')),
  CHECK ((state = 'skipped') = (skip_reason IS NOT NULL)),
  CHECK (octet_length(token_hash) = 32),
  CONSTRAINT fk_csat_surveys_customer_id FOREIGN KEY (workspace_id, customer_id) REFERENCES customers (workspace_id, id),
  CONSTRAINT fk_csat_surveys_delivery_email_message_id FOREIGN KEY (workspace_id, delivery_email_message_id) REFERENCES email_messages (workspace_id, id),
  CONSTRAINT fk_csat_surveys_issue_id FOREIGN KEY (workspace_id, issue_id) REFERENCES issues (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_csat_surveys_recipient_user_id FOREIGN KEY (recipient_user_id) REFERENCES users (id),
  CONSTRAINT fk_csat_surveys_team_id FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id),
  CONSTRAINT fk_csat_surveys_language_code FOREIGN KEY (language_code) REFERENCES languages (code),
  CONSTRAINT fk_csat_surveys_template_id FOREIGN KEY (workspace_id, template_id) REFERENCES csat_survey_templates (workspace_id, id),
  CONSTRAINT fk_csat_surveys_agent_id FOREIGN KEY (agent_id) REFERENCES users (id)
);
CREATE INDEX ix_csat_surveys_scheduled_at ON csat_surveys (scheduled_at) WHERE state='scheduled';
CREATE INDEX ix_csat_surveys_issue_id ON csat_surveys (workspace_id, issue_id);
CREATE INDEX ix_csat_surveys_team_id_answered_at ON csat_surveys (workspace_id, team_id, answered_at);
CREATE INDEX ix_csat_surveys_recipient_user_id_sent_at ON csat_surveys (workspace_id, recipient_user_id, sent_at desc);
CREATE INDEX ix_csat_surveys_expires_at ON csat_surveys (expires_at) WHERE state='sent';
CREATE INDEX ix_csat_surveys_customer_id ON csat_surveys (workspace_id, customer_id) WHERE customer_id IS NOT NULL;
CREATE INDEX ix_csat_surveys_delivery_email_message_id ON csat_surveys (workspace_id, delivery_email_message_id) WHERE delivery_email_message_id IS NOT NULL;
CREATE UNIQUE INDEX ux_csat_surveys_token ON csat_surveys (token_hash);
CREATE UNIQUE INDEX ux_csat_surveys_issue_scheduled ON csat_surveys (issue_id, scheduled_at);
CREATE UNIQUE INDEX ux_csat_surveys_open ON csat_surveys (issue_id) WHERE state IN ('scheduled', 'sent');
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON csat_surveys FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE csat_responses (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  survey_id uuid NOT NULL,
  issue_id uuid NOT NULL,
  team_id uuid NOT NULL,
  customer_id uuid,
  agent_id uuid,
  score smallint NOT NULL,
  comment_text text,
  source text NOT NULL,
  language_code text,
  answered_by_id uuid,
  ip_hash bytea,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (score BETWEEN 1 AND 5),
  CHECK (char_length(comment_text) <= 4000),
  CHECK (source IN ('email_link', 'in_ticket')),
  CONSTRAINT fk_csat_responses_answered_by_id FOREIGN KEY (answered_by_id) REFERENCES users (id),
  CONSTRAINT fk_csat_responses_customer_id FOREIGN KEY (workspace_id, customer_id) REFERENCES customers (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_csat_responses_issue_id FOREIGN KEY (workspace_id, issue_id) REFERENCES issues (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_csat_responses_team_id FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_csat_responses_survey_id FOREIGN KEY (workspace_id, survey_id) REFERENCES csat_surveys (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_csat_responses_agent_id FOREIGN KEY (agent_id) REFERENCES users (id)
);
CREATE INDEX ix_csat_responses_team_id_created_at ON csat_responses (workspace_id, team_id, created_at desc);
CREATE INDEX ix_csat_responses_agent_id_created_at ON csat_responses (workspace_id, agent_id, created_at desc);
CREATE INDEX ix_csat_responses_customer_id_created_at ON csat_responses (workspace_id, customer_id, created_at desc);
CREATE INDEX ix_csat_responses_score_created_at ON csat_responses (workspace_id, score, created_at);
CREATE INDEX ix_csat_responses_issue_id ON csat_responses (issue_id);
CREATE UNIQUE INDEX ux_csat_responses_survey ON csat_responses (survey_id);

REVOKE ALL ON csat_survey_templates, csat_surveys, csat_responses FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON csat_survey_templates, csat_surveys TO draqen_app;
GRANT SELECT, INSERT ON csat_responses TO draqen_app;
REVOKE UPDATE, DELETE ON csat_responses FROM draqen_app;
