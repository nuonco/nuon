-- Rolling back to a release older than drifted_objects_view_v7.
--
-- v7 and the input/source drift views depend on views that every startup migration
-- drops and recreates without CASCADE. An older release does not register them, so
-- its migrator cannot drop those views while v7 exists and fails.
--
-- 1. Stop the new release's API and worker processes.
-- 2. Verify the database connection, then run:
--      psql "$DATABASE_URL" -f services/ctl-api/internal/pkg/db/viewsql/rollback_drifts_view_v7.sql
-- 3. Run the old release's startup migrations, then start its processes.
--
-- This removes only the drift views, the producer outputs view, the drift refresh
-- triggers, functions and their two tables, which hold derived data the new release
-- rebuilds. It is safe to rerun.
-- Rolling forward recreates everything.
\set ON_ERROR_STOP on
BEGIN;
SET LOCAL lock_timeout = '2s';
DROP VIEW IF EXISTS drifted_objects_view_v7;
DROP VIEW IF EXISTS install_resource_drifts_view_v1;
DROP VIEW IF EXISTS install_producer_outputs_view_v1;
DO $$
DECLARE t record;
BEGIN
  FOR t IN
    SELECT tg.tgname, c.relname, p.proname
    FROM pg_trigger tg
    JOIN pg_class c ON c.oid = tg.tgrelid
    JOIN pg_proc p ON p.oid = tg.tgfoid
    WHERE NOT tg.tgisinternal AND p.proname LIKE 'install_drift_refresh_%'
  LOOP
    EXECUTE format('DROP TRIGGER IF EXISTS %I ON %I', t.tgname, t.relname);
    EXECUTE format('DROP FUNCTION IF EXISTS %I()', t.proname);
  END LOOP;
END $$;
DROP TABLE IF EXISTS install_drift_observations;
DROP TABLE IF EXISTS install_drift_refreshes;
DELETE FROM migrations WHERE name LIKE '158-install_drift_refresh_%';
COMMIT;
