-- Password reset by email (RUPI-512) replaces the recovery code. A reset link
-- carries a random token; only its SHA-256 is kept, it lives 30 minutes, and
-- using it deletes it, so it works once.
--
-- recovery_hash is no longer read or written. It becomes nullable rather than
-- dropped, so the build before this one keeps working until it is replaced
-- (Vercel migrates by hand, before or after the deploy); a later migration
-- drops it. The old codes are cleared: nothing accepts them any more.
ALTER TABLE web_svc.accounts ALTER COLUMN recovery_hash DROP NOT NULL;
UPDATE web_svc.accounts SET recovery_hash = NULL;

CREATE TABLE web_svc.password_resets (
    token_hash BYTEA PRIMARY KEY,
    user_id    UUID NOT NULL REFERENCES web_svc.accounts (user_id) ON DELETE CASCADE,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX password_resets_user_id ON web_svc.password_resets (user_id);
