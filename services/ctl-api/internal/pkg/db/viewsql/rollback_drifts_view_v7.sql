-- Rolling back to a release older than install_resource_state_view_v1, including earlier v7 releases.
--
-- The resource state and drift views depend on views that startup migrations
-- drop and recreate without CASCADE. Older migrators do not know to drop all
-- dependents first.
--
-- 1. Stop the new release's API and worker processes.
-- 2. Verify the database connection, then run:
--      psql "$DATABASE_URL" -f services/ctl-api/internal/pkg/db/viewsql/rollback_drifts_view_v7.sql
-- 3. Run the old release's startup migrations, then start its processes.
--
-- This removes only the resource state, drift and producer output views. It is safe to rerun.
-- Rolling forward recreates everything.
\set ON_ERROR_STOP on
BEGIN;
SET LOCAL lock_timeout = '2s';
DROP VIEW IF EXISTS drifted_objects_view_v7;
DROP VIEW IF EXISTS install_resource_state_view_v1;
DROP VIEW IF EXISTS inputs_drift_view_v1;
DROP VIEW IF EXISTS install_output_change_deploys_view_v1;
DROP VIEW IF EXISTS install_output_drifts_view_v1;
DROP VIEW IF EXISTS install_producer_outputs_view_v1;
DROP VIEW IF EXISTS install_run_outputs_view_v1;
COMMIT;
