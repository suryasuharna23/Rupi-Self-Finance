-- The Report Service reads transactions with a read-only role (ADR 0001).
-- The login role itself is created by cmd/migrate from a secret, so no
-- password appears here. This group role only carries the privileges.
DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'transaction_reader') THEN
        CREATE ROLE transaction_reader NOLOGIN;
    END IF;
END
$$;

GRANT USAGE ON SCHEMA transaction_svc TO transaction_reader;
GRANT SELECT ON transaction_svc.transactions, transaction_svc.categories TO transaction_reader;
