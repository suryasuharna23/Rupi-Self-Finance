-- Web login (RUPI-501) for the single-process run: the one-time codes from
-- /web and the login attempt counters live in PostgreSQL, so they survive a
-- restart and a sleeping host. The Kubernetes run keeps them in Redis instead.
CREATE SCHEMA IF NOT EXISTS web_svc;

-- A code is kept as typed (normalized), for 5 minutes, and used once. One live
-- code per account: issuing another replaces the old one.
CREATE TABLE web_svc.link_codes (
    code        TEXT PRIMARY KEY,
    user_id     UUID NOT NULL,
    external_id BIGINT NOT NULL,
    expires_at  TIMESTAMPTZ NOT NULL
);
CREATE UNIQUE INDEX link_codes_user ON web_svc.link_codes (user_id);
CREATE INDEX link_codes_expires ON web_svc.link_codes (expires_at);

-- Fixed-window counters per client address.
CREATE TABLE web_svc.login_attempts (
    client       TEXT NOT NULL,
    window_start TIMESTAMPTZ NOT NULL,
    attempts     INT NOT NULL,
    PRIMARY KEY (client, window_start)
);
