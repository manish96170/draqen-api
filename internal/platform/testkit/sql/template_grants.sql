-- TEST-ONLY and UNAPPROVED (the roles migration of U58 or F27-I02 owns the real grants): draqen_app gets DML on every table the
-- migrations created, and nothing on the migration bookkeeping tables except a read of app_releases.
DO $$ DECLARE s text; BEGIN
  FOR s IN SELECT nspname FROM pg_namespace WHERE nspname NOT LIKE 'pg\_%' AND nspname <> 'information_schema' LOOP
    EXECUTE format('GRANT USAGE ON SCHEMA %I TO draqen_app', s);
    EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA %I TO draqen_app', s);
    EXECUTE format('GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA %I TO draqen_app', s);
    EXECUTE format('ALTER DEFAULT PRIVILEGES IN SCHEMA %I GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO draqen_app', s);
    EXECUTE format('ALTER DEFAULT PRIVILEGES IN SCHEMA %I GRANT USAGE, SELECT ON SEQUENCES TO draqen_app', s);
  END LOOP;
END $$;
REVOKE ALL ON platform.schema_migrations, platform.app_releases FROM draqen_app;
GRANT SELECT ON platform.app_releases TO draqen_app;
