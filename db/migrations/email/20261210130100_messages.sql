-- +module: email
-- +phase: expand
-- Owner: F16 module (email), written by F14 (F14-44, data-model 05 section 13 step 9)
-- email_messages (6.4), email_message_attachments (6.5), issue_email_participants (6.6), email_suppressions (6.7) and email_loop_state (6.7, UNLOGGED: a 24 h counter that may be lost). email_messages is
-- not partitioned (the data model sizes it at about 3 million rows with indexed lists). email_messages.notification_id has no foreign key by design (notifications is partitioned). email_message_attachments
-- gets a surrogate key and a nullable file_id: a skipped attachment (too large, blocked) has no stored file and carries its skipped_reason (6.5). A message outlives its issue (issue_id SET NULL).
-- email_suppressions keeps released rows for audit (no DELETE for draqen_app). Grants (draqen_app only): SELECT, INSERT, UPDATE and DELETE, except email_suppressions (SELECT, INSERT, UPDATE).
-- +goose Up
CREATE TABLE email_messages (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  direction text NOT NULL,
  purpose text NOT NULL DEFAULT 'ticket',
  template_key text,
  notification_id uuid,
  status text NOT NULL,
  status_detail text,
  email_address_id uuid,
  issue_id uuid,
  comment_id uuid,
  match_method text,
  message_id_header text NOT NULL,
  in_reply_to text,
  references_ids text[] NOT NULL DEFAULT '{}',
  thread_key text,
  from_address citext NOT NULL,
  from_name text,
  to_addrs jsonb NOT NULL DEFAULT '[]',
  cc_addrs jsonb NOT NULL DEFAULT '[]',
  bcc_addrs jsonb NOT NULL DEFAULT '[]',
  reply_to_address citext,
  subject text,
  body_text text,
  body_has_html boolean NOT NULL DEFAULT false,
  raw_s3_key text,
  raw_size_bytes int,
  raw_sha256 bytea,
  is_auto_submitted boolean NOT NULL DEFAULT false,
  auto_reason text,
  spam_score real,
  provider text,
  provider_message_id text,
  attempts smallint NOT NULL DEFAULT 0,
  next_attempt_at timestamptz,
  sent_at timestamptz,
  delivered_at timestamptz,
  received_at timestamptz,
  bounced_at timestamptz,
  bounce_type text,
  bounce_diagnostic text,
  bounced_address citext,
  complained_at timestamptz,
  created_by_type text,
  created_by_id uuid,
  importance text NOT NULL DEFAULT 'normal',
  marked_by_id uuid,
  marked_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  from_display_name text,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (direction IN ('in', 'out')),
  CHECK (purpose IN ('ticket', 'ack', 'notification', 'csat', 'system')),
  CHECK (match_method IN ('in_reply_to', 'references', 'subject_token', 'reply_token', 'new_ticket', 'manual')),
  CHECK (bounce_type IN ('hard', 'soft', 'undetermined')),
  CHECK (created_by_type IN ('user', 'rule', 'system')),
  CHECK (provider IN ('ses', 'smtp', 'sendgrid', 'mailgun', 'imap')),
  CHECK (attempts >= 0),
  CHECK (importance IN ('normal', 'not_important', 'keep')),
  CHECK ((importance = 'normal') = (marked_at IS NULL)),
  CHECK ((direction = 'in' AND status IN ('received', 'processed', 'matched', 'ticket_created', 'quarantined', 'dropped_loop', 'dropped_auto_reply', 'dropped_suppressed', 'dropped_spam', 'dropped_rate_limited', 'dropped_too_large', 'failed')) OR (direction = 'out' AND status IN ('queued', 'sending', 'sent', 'delivered', 'deferred', 'bounced', 'complained', 'suppressed', 'failed'))),
  CHECK (direction = 'out' OR received_at IS NOT NULL),
  CHECK (char_length(message_id_header) <= 998),
  CONSTRAINT fk_email_messages_comment_id FOREIGN KEY (workspace_id, comment_id) REFERENCES comments (workspace_id, id) ON DELETE SET NULL (comment_id),
  CONSTRAINT fk_email_messages_email_address_id FOREIGN KEY (workspace_id, email_address_id) REFERENCES email_addresses (workspace_id, id) ON DELETE SET NULL (email_address_id),
  CONSTRAINT fk_email_messages_issue_id FOREIGN KEY (workspace_id, issue_id) REFERENCES issues (workspace_id, id) ON DELETE SET NULL (issue_id),
  CONSTRAINT fk_email_messages_marked_by_id FOREIGN KEY (marked_by_id) REFERENCES users (id)
);
CREATE INDEX ix_email_messages_message_id_header ON email_messages (workspace_id, message_id_header);
CREATE INDEX ix_email_messages_issue_id_created_at_id ON email_messages (workspace_id, issue_id, created_at, id) WHERE issue_id is not null;
CREATE INDEX ix_email_messages_thread_key ON email_messages (workspace_id, thread_key);
CREATE INDEX ix_email_messages_from_address_received_at ON email_messages (workspace_id, from_address, received_at desc) WHERE direction='in';
CREATE INDEX ix_email_messages_status_created_at ON email_messages (workspace_id, status, created_at desc) WHERE status in ('quarantined','failed','bounced');
CREATE INDEX ix_email_messages_provider_provider_message_id ON email_messages (provider, provider_message_id) WHERE provider_message_id is not null;
CREATE INDEX ix_email_messages_next_attempt_at ON email_messages (next_attempt_at) WHERE direction='out' and status in ('queued','deferred');
CREATE INDEX ix_email_messages_comment_id ON email_messages (comment_id);
CREATE INDEX ix_email_messages_email_address_id ON email_messages (email_address_id);
CREATE INDEX ix_email_messages_created_at_id ON email_messages (workspace_id, created_at, id) WHERE importance='not_important';
CREATE UNIQUE INDEX ux_email_messages_header ON email_messages (workspace_id, direction, message_id_header);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON email_messages FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE email_message_attachments (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  email_message_id uuid NOT NULL,
  file_id uuid,
  attachment_id uuid,
  content_id text,
  disposition text NOT NULL,
  original_filename text,
  skipped_reason text,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (disposition IN ('attachment', 'inline')),
  CHECK (skipped_reason IN ('too_large', 'blocked_type', 'scan_failed', 'limit_count')),
  CHECK ((skipped_reason IS NULL) = (file_id IS NOT NULL)),
  CONSTRAINT fk_email_message_attachments_attachment_id FOREIGN KEY (workspace_id, attachment_id) REFERENCES attachments (workspace_id, id),
  CONSTRAINT fk_email_message_attachments_email_message_id FOREIGN KEY (workspace_id, email_message_id) REFERENCES email_messages (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_email_message_attachments_file_id FOREIGN KEY (workspace_id, file_id) REFERENCES files (workspace_id, id)
);
CREATE INDEX ix_email_message_attachments_email_message_id ON email_message_attachments (email_message_id);
CREATE INDEX ix_email_message_attachments_file_id ON email_message_attachments (file_id);
CREATE INDEX ix_email_message_attachments_attachment_id ON email_message_attachments (workspace_id, attachment_id) WHERE attachment_id IS NOT NULL;
CREATE UNIQUE INDEX ux_email_message_attachments_file ON email_message_attachments (email_message_id, file_id) WHERE file_id IS NOT NULL;
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON email_message_attachments FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE issue_email_participants (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  issue_id uuid NOT NULL,
  email citext NOT NULL,
  name text,
  role text NOT NULL,
  contact_id uuid,
  user_id uuid,
  added_from_message_id uuid,
  is_muted boolean NOT NULL DEFAULT false,
  removed_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (role IN ('requester', 'cc')),
  CONSTRAINT fk_issue_email_participants_added_from_message_id FOREIGN KEY (workspace_id, added_from_message_id) REFERENCES email_messages (workspace_id, id) ON DELETE SET NULL (added_from_message_id),
  CONSTRAINT fk_issue_email_participants_contact_id FOREIGN KEY (workspace_id, contact_id) REFERENCES customer_contacts (workspace_id, id) ON DELETE SET NULL (contact_id),
  CONSTRAINT fk_issue_email_participants_issue_id FOREIGN KEY (workspace_id, issue_id) REFERENCES issues (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_issue_email_participants_user_id FOREIGN KEY (user_id) REFERENCES users (id)
);
CREATE INDEX ix_issue_email_participants_issue_id ON issue_email_participants (issue_id) WHERE removed_at is null;
CREATE INDEX ix_issue_email_participants_lower_email ON issue_email_participants (workspace_id, lower(email::text));
CREATE INDEX ix_issue_email_participants_added_from_message_id ON issue_email_participants (workspace_id, added_from_message_id) WHERE added_from_message_id IS NOT NULL;
CREATE INDEX ix_issue_email_participants_contact_id ON issue_email_participants (workspace_id, contact_id) WHERE contact_id IS NOT NULL;
CREATE UNIQUE INDEX ux_issue_email_participants_email ON issue_email_participants (issue_id, email) WHERE removed_at IS NULL;
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON issue_email_participants FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE email_suppressions (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  address citext NOT NULL,
  reason text NOT NULL,
  integration_id uuid,
  source_message_id uuid,
  expires_at timestamptz,
  created_by_id uuid,
  released_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (reason IN ('bounce_hard', 'bounce_soft_repeated', 'complaint', 'manual', 'unsubscribe')),
  CONSTRAINT fk_email_suppressions_source_message_id FOREIGN KEY (workspace_id, source_message_id) REFERENCES email_messages (workspace_id, id) ON DELETE SET NULL (source_message_id),
  CONSTRAINT fk_email_suppressions_integration_id FOREIGN KEY (workspace_id, integration_id) REFERENCES integrations (workspace_id, id),
  CONSTRAINT fk_email_suppressions_created_by_id FOREIGN KEY (created_by_id) REFERENCES users (id)
);
CREATE INDEX ix_email_suppressions_expires_at ON email_suppressions (expires_at) WHERE expires_at is not null and released_at is null;
CREATE INDEX ix_email_suppressions_integration_id ON email_suppressions (workspace_id, integration_id) WHERE integration_id IS NOT NULL;
CREATE INDEX ix_email_suppressions_source_message_id ON email_suppressions (workspace_id, source_message_id) WHERE source_message_id IS NOT NULL;
CREATE UNIQUE INDEX ux_email_suppressions_active ON email_suppressions (workspace_id, address) WHERE released_at IS NULL;
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON email_suppressions FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE email_loop_state (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  sender_address citext NOT NULL,
  window_started_at timestamptz NOT NULL DEFAULT now(),
  inbound_count int NOT NULL DEFAULT 0,
  blocked_until timestamptz,
  last_ack_at timestamptz,
  auto_reply_count_24h smallint NOT NULL DEFAULT 0,
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (workspace_id, sender_address),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (inbound_count >= 0),
  CHECK (auto_reply_count_24h >= 0)
);
ALTER TABLE email_loop_state SET UNLOGGED;
CREATE INDEX ix_email_loop_state_updated_at ON email_loop_state (updated_at);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON email_loop_state FOR EACH ROW EXECUTE FUNCTION set_updated_at();

REVOKE ALL ON email_messages, email_message_attachments, issue_email_participants, email_suppressions, email_loop_state FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON email_messages, email_message_attachments, issue_email_participants, email_loop_state TO draqen_app;
GRANT SELECT, INSERT, UPDATE ON email_suppressions TO draqen_app;
REVOKE DELETE ON email_suppressions FROM draqen_app;
