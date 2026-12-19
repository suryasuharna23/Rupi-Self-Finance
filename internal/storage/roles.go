package storage

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// ReportRole is the login the Report Service connects as (ADR 0001).
const ReportRole = "report_svc"

// EnsureReportRole creates the Report Service's login role if needed, sets its
// password, and makes it a member of transaction_reader, which carries the
// read-only grants from migration 000005. The password comes from a secret at
// run time, so it never appears in a migration or an image. Running it again
// rotates the password.
func EnsureReportRole(ctx context.Context, db *pgxpool.Pool, password string) error {
	if password == "" {
		return errors.New("report role password is empty")
	}
	if _, err := db.Exec(ctx, `
		DO $$
		BEGIN
			IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'report_svc') THEN
				CREATE ROLE report_svc LOGIN;
			END IF;
		END
		$$`); err != nil {
		return fmt.Errorf("create report role: %w", err)
	}
	// CREATE/ALTER ROLE cannot take a bind parameter for the password, so let
	// the server quote it as a literal.
	var alter string
	if err := db.QueryRow(ctx, `SELECT format('ALTER ROLE report_svc WITH LOGIN PASSWORD %L', $1::text)`, password).Scan(&alter); err != nil {
		return fmt.Errorf("quote report role password: %w", err)
	}
	if _, err := db.Exec(ctx, alter); err != nil {
		return fmt.Errorf("set report role password: %w", err)
	}
	if _, err := db.Exec(ctx, `GRANT transaction_reader TO report_svc`); err != nil {
		return fmt.Errorf("grant read access to report role: %w", err)
	}
	return nil
}
