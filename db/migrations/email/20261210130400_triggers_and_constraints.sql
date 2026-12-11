-- +module: email
-- +phase: expand
-- Owner: F16 module (email), written by F14 (F14-44, data-model 05 section 13 step 13 and section 8)
-- Immutability of the core columns of email_messages (section 8): the headers, the addresses, the subject, the raw hash and the arrival time never change after insert; status, delivery and
-- bounce columns stay updatable. raw_s3_key may be set to null (retention purge of the raw message, D-sd-11) and nothing else. A SECURITY INVOKER trigger function with no EXECUTE grant. Grants: none.
-- +goose Up
CREATE FUNCTION email.trg_message_core() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  IF NEW.direction IS DISTINCT FROM OLD.direction OR NEW.purpose IS DISTINCT FROM OLD.purpose OR NEW.message_id_header IS DISTINCT FROM OLD.message_id_header
     OR NEW.in_reply_to IS DISTINCT FROM OLD.in_reply_to OR NEW.references_ids IS DISTINCT FROM OLD.references_ids OR NEW.thread_key IS DISTINCT FROM OLD.thread_key
     OR NEW.from_address IS DISTINCT FROM OLD.from_address OR NEW.from_name IS DISTINCT FROM OLD.from_name OR NEW.to_addrs IS DISTINCT FROM OLD.to_addrs
     OR NEW.cc_addrs IS DISTINCT FROM OLD.cc_addrs OR NEW.bcc_addrs IS DISTINCT FROM OLD.bcc_addrs OR NEW.reply_to_address IS DISTINCT FROM OLD.reply_to_address
     OR NEW.subject IS DISTINCT FROM OLD.subject OR NEW.raw_sha256 IS DISTINCT FROM OLD.raw_sha256 OR NEW.received_at IS DISTINCT FROM OLD.received_at
     OR (NEW.raw_s3_key IS DISTINCT FROM OLD.raw_s3_key AND NEW.raw_s3_key IS NOT NULL) THEN
    RAISE EXCEPTION 'the core columns of an email message are immutable' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;
CREATE TRIGGER message_core BEFORE UPDATE ON email_messages FOR EACH ROW EXECUTE FUNCTION email.trg_message_core();
REVOKE ALL ON FUNCTION email.trg_message_core() FROM PUBLIC;
