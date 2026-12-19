//go:build integration

package storage_test

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/suryasuharna23/rupi/internal/storage"
	"github.com/suryasuharna23/rupi/internal/storage/storagetest"
)

func TestMain(m *testing.M) { os.Exit(storagetest.Run(m)) }

func connectAs(t *testing.T, password string) (*pgx.Conn, error) {
	t.Helper()
	cfg := storagetest.DB(t).Config().ConnConfig.Copy()
	cfg.User, cfg.Password = storage.ReportRole, password
	return pgx.ConnectConfig(context.Background(), cfg)
}

func TestEnsureReportRoleCanReadButNotWrite(t *testing.T) {
	ctx := context.Background()
	db := storagetest.DB(t)
	if err := storage.EnsureReportRole(ctx, db, "first-pw"); err != nil {
		t.Fatal(err)
	}
	conn, err := connectAs(t, "first-pw")
	if err != nil {
		t.Fatalf("report login: %v", err)
	}
	defer conn.Close(ctx)

	var n int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM transaction_svc.transactions`).Scan(&n); err != nil {
		t.Errorf("read transactions: %v", err)
	}
	for name, stmt := range map[string]string{
		"delete transactions": `DELETE FROM transaction_svc.transactions`,
		"read users":          `SELECT count(*) FROM user_svc.users`,
		"create table":        `CREATE TABLE transaction_svc.x (id int)`,
	} {
		if _, err := conn.Exec(ctx, stmt); err == nil {
			t.Errorf("%s was allowed for the report login", name)
		}
	}

	// Running it again rotates the password.
	if err := storage.EnsureReportRole(ctx, db, "second-pw"); err != nil {
		t.Fatal(err)
	}
	if c, err := connectAs(t, "first-pw"); err == nil {
		c.Close(ctx)
		t.Error("the old password still works after rotation")
	}
	c, err := connectAs(t, "second-pw")
	if err != nil {
		t.Fatalf("login with the new password: %v", err)
	}
	c.Close(ctx)
}

func TestEnsureReportRoleQuotesThePassword(t *testing.T) {
	ctx := context.Background()
	const tricky = `p'a"s;s--w$$rd`
	if err := storage.EnsureReportRole(ctx, storagetest.DB(t), tricky); err != nil {
		t.Fatal(err)
	}
	c, err := connectAs(t, tricky)
	if err != nil {
		t.Fatalf("login with a password full of special characters: %v", err)
	}
	c.Close(ctx)
	if err := storage.EnsureReportRole(ctx, storagetest.DB(t), ""); err == nil {
		t.Error("an empty password must be rejected")
	}
}
