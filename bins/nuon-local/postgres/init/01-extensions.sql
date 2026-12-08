-- ctl-api migrations use hstore columns. Runs once, on first init of the postgres volume.
CREATE EXTENSION IF NOT EXISTS hstore;
