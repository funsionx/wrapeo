\set ON_ERROR_STOP on
\getenv reader_password WRAPEO_ANALYTICS_DB_PASSWORD
\if :{?wrapeo_reader}
\else
\set wrapeo_reader wrapeo_analytics
\endif

BEGIN;
SET LOCAL password_encryption = 'scram-sha-256';

SELECT format('CREATE ROLE %I', :'wrapeo_reader') WHERE NOT EXISTS (
    SELECT 1 FROM pg_roles WHERE rolname = :'wrapeo_reader'
) \gexec

ALTER ROLE :"wrapeo_reader" LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD :'reader_password';
GRANT CONNECT ON DATABASE :"DBNAME" TO :"wrapeo_reader";
GRANT USAGE ON SCHEMA :"wrapeo_schema" TO :"wrapeo_reader";
GRANT SELECT ON :"wrapeo_schema".analytics_procedures_v1,
                :"wrapeo_schema".analytics_versions_v1,
                :"wrapeo_schema".analytics_runs_v1 TO :"wrapeo_reader";
ALTER ROLE :"wrapeo_reader" IN DATABASE :"DBNAME" SET search_path = :"wrapeo_schema";
ALTER ROLE :"wrapeo_reader" IN DATABASE :"DBNAME" SET default_transaction_read_only = on;

COMMIT;
