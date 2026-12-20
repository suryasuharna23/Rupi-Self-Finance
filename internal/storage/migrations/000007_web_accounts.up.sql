-- Accounts that sign in with an email and a password, with no Telegram (RUPI-501).
-- The person still has a user_svc.users row, so every other service works as
-- before. Telegram IDs are positive, so a web-only person gets a negative
-- number in the telegram_id column, from this sequence: it never collides.
CREATE SEQUENCE user_svc.web_external_id_seq
    INCREMENT BY -1 MINVALUE -9223372036854775808 MAXVALUE -1 START WITH -1;

CREATE TABLE web_svc.accounts (
    user_id              UUID PRIMARY KEY,
    email                TEXT NOT NULL UNIQUE, -- lowercase; never verified, it is only a login name
    password_hash        TEXT NOT NULL,        -- argon2id, PHC string
    recovery_hash        BYTEA NOT NULL,       -- sha256 of the recovery code shown once
    -- A session issued before this moment is refused. A new password sets it to now.
    sessions_valid_after TIMESTAMPTZ NOT NULL DEFAULT 'epoch',
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now()
);
