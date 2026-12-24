//go:build integration

package user_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/suryasuharna23/rupi/internal/parser"
	"github.com/suryasuharna23/rupi/internal/storage/storagetest"
	"github.com/suryasuharna23/rupi/internal/user"
)

func TestMain(m *testing.M) { os.Exit(storagetest.Run(m)) }

func TestGetOrCreate(t *testing.T) {
	ctx := context.Background()
	store := user.NewStore(storagetest.DB(t))
	tgID := storagetest.TelegramID()

	first, created, err := store.GetOrCreate(ctx, tgID)
	if err != nil {
		t.Fatal(err)
	}
	if !created || first.TelegramID != tgID || first.Timezone != "Asia/Jakarta" || first.Onboarded {
		t.Fatalf("first GetOrCreate = %+v, created %v", first, created)
	}

	again, created, err := store.GetOrCreate(ctx, tgID)
	if err != nil {
		t.Fatal(err)
	}
	if created || again.ID != first.ID {
		t.Errorf("second GetOrCreate = %s (created %v), want existing %s", again.ID, created, first.ID)
	}

	if err := store.CompleteOnboarding(ctx, first.ID, "Dina"); err != nil {
		t.Fatal(err)
	}
	onboarded, _, err := store.GetOrCreate(ctx, tgID)
	if err != nil {
		t.Fatal(err)
	}
	if !onboarded.Onboarded || onboarded.DisplayName != "Dina" {
		t.Errorf("after onboarding = %+v", onboarded)
	}
	if err := store.SetTimezone(ctx, first.ID, "Asia/Makassar"); err != nil {
		t.Fatal(err)
	}
	updated, _, err := store.GetOrCreate(ctx, tgID)
	if err != nil || updated.Timezone != "Asia/Makassar" {
		t.Errorf("timezone = %q, %v; want Asia/Makassar", updated.Timezone, err)
	}
}

func TestGetOrCreateAfterSoftDelete(t *testing.T) {
	ctx := context.Background()
	store := user.NewStore(storagetest.DB(t))
	tgID := storagetest.TelegramID()

	old, _, err := store.GetOrCreate(ctx, tgID)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.CompleteOnboarding(ctx, old.ID, "Dina"); err != nil {
		t.Fatal(err)
	}
	if err := store.Delete(ctx, old.ID); err != nil {
		t.Fatal(err)
	}

	fresh, created, err := store.GetOrCreate(ctx, tgID)
	if err != nil {
		t.Fatal(err)
	}
	if !created || fresh.ID == old.ID {
		t.Errorf("GetOrCreate after delete = %s (created %v), want a new user, not %s", fresh.ID, created, old.ID)
	}
	if fresh.Onboarded || fresh.DisplayName != "" {
		t.Errorf("new user inherited the old profile: %+v", fresh)
	}
}

func TestPurgeDeletedRemovesOwnedDataAfterThirtyDays(t *testing.T) {
	ctx := context.Background()
	db := storagetest.DB(t)
	store := user.NewStore(db)
	old := storagetest.NewUser(t)
	recent := storagetest.NewUser(t)
	category := ""
	if err := db.QueryRow(ctx, `INSERT INTO transaction_svc.categories (user_id, name, type) VALUES ($1, 'Custom', 1) RETURNING id`, old).Scan(&category); err != nil {
		t.Fatal(err)
	}
	var transactionID string
	if err := db.QueryRow(ctx, `INSERT INTO transaction_svc.transactions (user_id, type, amount, category_id, occurred_at) VALUES ($1, 1, 1000, $2, now()) RETURNING id`, old, category).Scan(&transactionID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO transaction_svc.transaction_edits (transaction_id, field, old_value, new_value) VALUES ($1, 'amount', '500', '1000')`, transactionID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO parser_svc.parser_logs (user_id_hash, text_redacted, result, source, latency_ms) VALUES ($1, 'redacted', '{}', 'RULE', 0)`, parser.HashUserID(old)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO parser_svc.llm_usage (user_id, day, calls) VALUES ($1, CURRENT_DATE, 1)`, old); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO web_svc.chat_sessions (id, user_id) VALUES (gen_random_uuid(), $1)`, old); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE user_svc.users SET deleted_at = now() - interval '31 days' WHERE id = $1`, old); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE user_svc.users SET deleted_at = now() - interval '29 days' WHERE id = $1`, recent); err != nil {
		t.Fatal(err)
	}
	n, err := store.PurgeDeleted(ctx, time.Now().Add(-30*24*time.Hour))
	if err != nil || n != 1 {
		t.Fatalf("purge = %d, %v; want 1", n, err)
	}
	for _, query := range []string{
		`SELECT count(*) FROM user_svc.users WHERE id = $1`,
		`SELECT count(*) FROM transaction_svc.transactions WHERE user_id = $1`,
		`SELECT count(*) FROM transaction_svc.categories WHERE user_id = $1`,
		`SELECT count(*) FROM transaction_svc.transaction_edits WHERE transaction_id = $1`,
		`SELECT count(*) FROM web_svc.chat_sessions WHERE user_id = $1`,
	} {
		id := old
		if query == `SELECT count(*) FROM transaction_svc.transaction_edits WHERE transaction_id = $1` {
			id = transactionID
		}
		var count int
		if err := db.QueryRow(ctx, query, id).Scan(&count); err != nil || count != 0 {
			t.Errorf("%s = %d, %v", query, count, err)
		}
	}
	var logs, survivors int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM parser_svc.parser_logs WHERE user_id_hash = $1`, parser.HashUserID(old)).Scan(&logs); err != nil || logs != 0 {
		t.Errorf("logs = %d, %v", logs, err)
	}
	var usageRows int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM parser_svc.llm_usage WHERE user_id = $1`, old).Scan(&usageRows); err != nil || usageRows != 0 {
		t.Errorf("usage rows = %d, %v", usageRows, err)
	}
	if err := db.QueryRow(ctx, `SELECT count(*) FROM user_svc.users WHERE id = $1`, recent).Scan(&survivors); err != nil || survivors != 1 {
		t.Errorf("recent user = %d, %v", survivors, err)
	}
}
