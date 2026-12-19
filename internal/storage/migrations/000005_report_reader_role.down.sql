REVOKE SELECT ON transaction_svc.transactions, transaction_svc.categories FROM transaction_reader;
REVOKE USAGE ON SCHEMA transaction_svc FROM transaction_reader;
-- The role is kept: it is cluster-wide and may own the report_svc login's membership.
