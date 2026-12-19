DROP INDEX IF EXISTS transaction_svc.transactions_message_position;
ALTER TABLE transaction_svc.transactions DROP COLUMN IF EXISTS position;
