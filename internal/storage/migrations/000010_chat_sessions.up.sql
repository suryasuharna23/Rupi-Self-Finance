-- Chat sessions for Record (RUPI-522). Until now the web chat lived only in
-- the open tab. A session is one conversation the person can come back to from
-- any device; its messages are the text shown in the bubbles (the person's own
-- words, and the replies), never the buttons, which only fit the moment.
--
-- The session id is made by the app, so a first message that is retried after
-- a lost answer lands in the same session. client_id is the message's own id:
-- a retried message is stored once.
--
-- No foreign key to user_svc.users (one schema per service); the purge of a
-- deleted account removes its sessions, and the messages go with them.
CREATE TABLE web_svc.chat_sessions (
    id         UUID PRIMARY KEY,
    user_id    UUID NOT NULL,
    title      TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX chat_sessions_user_recent ON web_svc.chat_sessions (user_id, updated_at DESC);
-- The daily purge deletes chats nobody wrote in for 30 days.
CREATE INDEX chat_sessions_idle ON web_svc.chat_sessions (updated_at);

CREATE TABLE web_svc.chat_messages (
    id         BIGSERIAL PRIMARY KEY,
    session_id UUID NOT NULL REFERENCES web_svc.chat_sessions (id) ON DELETE CASCADE,
    client_id  TEXT,             -- the id of the person's message; NULL for replies
    who        TEXT NOT NULL CHECK (who IN ('me', 'bot')),
    text       TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (session_id, client_id)
);
CREATE INDEX chat_messages_session ON web_svc.chat_messages (session_id, id);
