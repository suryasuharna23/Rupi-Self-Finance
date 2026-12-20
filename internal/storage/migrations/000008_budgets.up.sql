-- A monthly spending budget per person (RUPI-507), set from the web dashboard.
-- One overall limit for now; per-category budgets can join this schema later.
CREATE SCHEMA IF NOT EXISTS budget_svc;

CREATE TABLE budget_svc.budgets (
    user_id       UUID PRIMARY KEY,
    monthly_limit BIGINT NOT NULL CHECK (monthly_limit > 0), -- rupiah
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
