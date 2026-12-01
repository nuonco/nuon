-- Rolling back to a release older than drifted_objects_view_v6.
--
-- v6 depends on the live views, which every startup migration drops and recreates
-- without CASCADE. An older release does not register v6, so its migrator cannot drop
-- the live views while v6 exists and fails.
--
-- 1. Stop the new release's API processes.
-- 2. Verify the database connection, then run:
--      psql "$DATABASE_URL" -f services/ctl-api/internal/pkg/db/viewsql/rollback_drifts_view_v6.sql
-- 3. Run the old release's startup migrations, then start its processes.
--
-- This drops only v6, which holds no data, and is safe to rerun. Rolling forward
-- recreates it.
SET lock_timeout = '2s';
DROP VIEW IF EXISTS drifted_objects_view_v6;
