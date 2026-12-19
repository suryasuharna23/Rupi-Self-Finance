-- CreateTransactions is idempotent per source message (RUPI-204). One message
-- can create several transactions, so the unique key includes the position of
-- the transaction within the message.
ALTER TABLE transaction_svc.transactions ADD COLUMN position SMALLINT NOT NULL DEFAULT 0;

UPDATE transaction_svc.transactions t SET position = n.position
FROM (
    SELECT id, (row_number() OVER (PARTITION BY user_id, source_message_id ORDER BY created_at, id) - 1)::smallint AS position
    FROM transaction_svc.transactions
    WHERE source_message_id <> ''
) n
WHERE t.id = n.id;

CREATE UNIQUE INDEX transactions_message_position
    ON transaction_svc.transactions (user_id, source_message_id, position)
    WHERE source_message_id <> '';
