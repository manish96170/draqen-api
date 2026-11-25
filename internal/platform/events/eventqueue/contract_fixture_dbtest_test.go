//go:build dbtest

package eventqueue_test

// contractFixture makes the roles of this suite meet events.RelayContract. The real roles migration (U58) does not yet: the seven violations are
// recorded owner decisions and are asserted by roles_conform_test.go (tags dbtest rolesconform), which stays red until the owner decides. This
// fixture exists only in the throwaway template of this suite and never relaxes the migration: it narrows the system role's outbox and inbox
// policies to instance rows, removes direct partition privileges and gives draqen_app the columns the contract names.
const contractFixture = `
DO $$ DECLARE r record; BEGIN
  FOR r IN SELECT tablename, policyname FROM pg_policies WHERE tablename IN ('outbox', 'consumer_inbox') AND 'draqen_system' = ANY (roles::text[]) LOOP
    EXECUTE format('DROP POLICY %I ON %I', r.policyname, r.tablename);
  END LOOP;
  FOR r IN SELECT c.oid::regclass AS rel FROM pg_inherits i JOIN pg_class c ON c.oid = i.inhrelid JOIN pg_class p ON p.oid = i.inhparent
      WHERE p.relname IN ('outbox', 'consumer_inbox') LOOP
    EXECUTE format('REVOKE ALL ON %s FROM draqen_app, draqen_system', r.rel);
  END LOOP;
END $$;
GRANT SELECT (id, created_at, workspace_id, sync_id, seq, type, ordering_key, topics, relayed_at, attempts, next_attempt_at, envelope) ON outbox TO draqen_app;
GRANT UPDATE (relayed_at, attempts, next_attempt_at) ON outbox TO draqen_app;
GRANT SELECT, INSERT ON consumer_inbox TO draqen_app;
CREATE POLICY system_sel ON outbox FOR SELECT TO draqen_system USING (true);
CREATE POLICY system_upd ON outbox FOR UPDATE TO draqen_system USING (workspace_id IS NULL) WITH CHECK (workspace_id IS NULL);
CREATE POLICY system_ins ON outbox FOR INSERT TO draqen_system WITH CHECK (workspace_id IS NULL);
CREATE POLICY system_sel ON consumer_inbox FOR SELECT TO draqen_system USING (workspace_id IS NULL);
CREATE POLICY system_ins ON consumer_inbox FOR INSERT TO draqen_system WITH CHECK (workspace_id IS NULL);`
