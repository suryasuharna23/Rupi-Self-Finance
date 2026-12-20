// Package transaction owns transaction and category data (the future
// Transaction Service in Phase 2). Every query must filter by user_id (SEC-02).
package transaction

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgerrcode"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/suryasuharna23/rupi/internal/parser"
)

var ErrNotFound = errors.New("transaction not found")
var ErrInvalidCategory = errors.New("invalid category for transaction")

// ErrAlreadyExists means transactions for this source message were already stored.
var ErrAlreadyExists = errors.New("transactions for this message already exist")

// UndoWindow is how far back /undo reaches (FR-15).
const UndoWindow = 24 * time.Hour

type Transaction struct {
	ID          string
	Type        parser.TransactionType
	Amount      int64
	Description string
	Category    string
	OccurredAt  time.Time
}

type Store struct{ db *pgxpool.Pool }

func NewStore(db *pgxpool.Pool) *Store { return &Store{db: db} }

// Create stores every transaction from one message atomically.
func (s *Store) Create(ctx context.Context, userID, sourceMessageID string, source parser.Source, txs []parser.ParsedTransaction) ([]Transaction, error) {
	out := make([]Transaction, 0, len(txs))
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		for i, p := range txs {
			var id string
			err := tx.QueryRow(ctx, `
				INSERT INTO transaction_svc.transactions
					(user_id, type, amount, description, category_id, occurred_at, source_message_id, parser_source, position)
				VALUES ($1, $2, $3, $4, (
					SELECT id FROM transaction_svc.categories
					WHERE name = $5 AND type = $2 AND (user_id IS NULL OR user_id = $1)
					ORDER BY user_id NULLS LAST LIMIT 1
				), $6, $7, $8, $9)
				RETURNING id`,
				userID, int(p.Type), p.Amount, p.Description, p.Category, p.OccurredAt, sourceMessageID, source.String(), i,
			).Scan(&id)
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == pgerrcode.UniqueViolation && pgErr.ConstraintName == "transactions_message_position" {
				return ErrAlreadyExists
			}
			if err != nil {
				return fmt.Errorf("insert transaction: %w", err)
			}
			out = append(out, Transaction{ID: id, Type: p.Type, Amount: p.Amount, Description: p.Description, Category: p.Category, OccurredAt: p.OccurredAt})
		}
		return nil
	})
	return out, err
}

// UpdateAmount corrects the amount and records an audit trail (FR-14).
func (s *Store) UpdateAmount(ctx context.Context, userID, txID string, amount int64) (Transaction, error) {
	var t Transaction
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var old int64
		err := tx.QueryRow(ctx, `
			SELECT amount FROM transaction_svc.transactions
			WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL FOR UPDATE`, txID, userID).Scan(&old)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `
			UPDATE transaction_svc.transactions t SET amount = $3, updated_at = now()
			FROM transaction_svc.categories c
			WHERE t.id = $1 AND t.user_id = $2 AND c.id = t.category_id
			RETURNING t.id, t.type, t.amount, t.description, c.name, t.occurred_at`, txID, userID, amount,
		).Scan(&t.ID, &t.Type, &t.Amount, &t.Description, &t.Category, &t.OccurredAt)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO transaction_svc.transaction_edits (transaction_id, field, old_value, new_value)
			VALUES ($1, 'amount', $2, $3)`, txID, strconv.FormatInt(old, 10), strconv.FormatInt(amount, 10))
		return err
	})
	return t, err
}

func (s *Store) UpdateCategory(ctx context.Context, userID, txID, category string) (Transaction, error) {
	return s.updateField(ctx, userID, txID, "category", category)
}

func (s *Store) UpdateDescription(ctx context.Context, userID, txID, description string) (Transaction, error) {
	return s.updateField(ctx, userID, txID, "description", description)
}

func (s *Store) UpdateDate(ctx context.Context, userID, txID string, date time.Time) (Transaction, error) {
	return s.updateField(ctx, userID, txID, "occurred_at", date)
}

// UpdateType turns an expense into income or back, and moves it to a category
// of the new type in the same step: a category belongs to one type. Both
// changes are recorded in the audit trail (RUPI-509).
func (s *Store) UpdateType(ctx context.Context, userID, txID string, typ parser.TransactionType, category string) (Transaction, error) {
	if typ != parser.TypeExpense && typ != parser.TypeIncome {
		return Transaction{}, ErrInvalidCategory
	}
	var out Transaction
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var old Transaction
		err := tx.QueryRow(ctx, `
			SELECT t.id, t.type, t.amount, t.description, c.name, t.occurred_at
			FROM transaction_svc.transactions t
			JOIN transaction_svc.categories c ON c.id = t.category_id
			WHERE t.id = $1 AND t.user_id = $2 AND t.deleted_at IS NULL FOR UPDATE OF t`, txID, userID,
		).Scan(&old.ID, &old.Type, &old.Amount, &old.Description, &old.Category, &old.OccurredAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		var categoryID string
		err = tx.QueryRow(ctx, `SELECT id FROM transaction_svc.categories
			WHERE name = $1 AND type = $2 AND (user_id IS NULL OR user_id = $3)
			ORDER BY user_id NULLS LAST LIMIT 1`, category, int(typ), userID).Scan(&categoryID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrInvalidCategory
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE transaction_svc.transactions SET type = $2, category_id = $3, updated_at = now() WHERE id = $1`,
			txID, int(typ), categoryID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO transaction_svc.transaction_edits (transaction_id, field, old_value, new_value)
			VALUES ($1, 'type', $2, $3), ($1, 'category', $4, $5)`, txID, old.Type.String(), typ.String(), old.Category, category); err != nil {
			return err
		}
		old.Type, old.Category = typ, category
		out = old
		return nil
	})
	return out, err
}

// updateField accepts only the three fields above. The row lock, update, and
// edit record share a transaction so the audit trail always matches the data.
func (s *Store) updateField(ctx context.Context, userID, txID, field string, value any) (Transaction, error) {
	var out Transaction
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var old Transaction
		err := tx.QueryRow(ctx, `
			SELECT t.id, t.type, t.amount, t.description, c.name, t.occurred_at
			FROM transaction_svc.transactions t
			JOIN transaction_svc.categories c ON c.id = t.category_id
			WHERE t.id = $1 AND t.user_id = $2 AND t.deleted_at IS NULL FOR UPDATE OF t`, txID, userID,
		).Scan(&old.ID, &old.Type, &old.Amount, &old.Description, &old.Category, &old.OccurredAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		var oldValue, newValue string
		switch field {
		case "category":
			name := value.(string)
			var categoryID string
			err = tx.QueryRow(ctx, `SELECT id FROM transaction_svc.categories
				WHERE name = $1 AND type = $2 AND (user_id IS NULL OR user_id = $3)
				ORDER BY user_id NULLS LAST LIMIT 1`, name, int(old.Type), userID).Scan(&categoryID)
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrInvalidCategory
			}
			if err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `UPDATE transaction_svc.transactions SET category_id = $2, updated_at = now() WHERE id = $1`, txID, categoryID)
			oldValue, newValue = old.Category, name
			old.Category = name
		case "description":
			newValue = value.(string)
			oldValue = old.Description
			_, err = tx.Exec(ctx, `UPDATE transaction_svc.transactions SET description = $2, updated_at = now() WHERE id = $1`, txID, newValue)
			old.Description = newValue
		case "occurred_at":
			date := value.(time.Time)
			oldValue, newValue = old.OccurredAt.Format(time.RFC3339Nano), date.Format(time.RFC3339Nano)
			_, err = tx.Exec(ctx, `UPDATE transaction_svc.transactions SET occurred_at = $2, updated_at = now() WHERE id = $1`, txID, date)
			old.OccurredAt = date
		default:
			return fmt.Errorf("unsupported edit field %q", field)
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO transaction_svc.transaction_edits (transaction_id, field, old_value, new_value) VALUES ($1, $2, $3, $4)`, txID, field, oldValue, newValue)
		out = old
		return err
	})
	return out, err
}

// FindByMessage finds the transactions created by a message for the edit UI.
func (s *Store) FindByMessage(ctx context.Context, userID, messageID string) ([]Transaction, error) {
	rows, err := s.db.Query(ctx, `
		SELECT t.id, t.type, t.amount, t.description, c.name, t.occurred_at
		FROM transaction_svc.transactions t JOIN transaction_svc.categories c ON c.id = t.category_id
		WHERE t.user_id = $1 AND t.source_message_id = $2 AND t.deleted_at IS NULL
		ORDER BY t.created_at, t.id`, userID, messageID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Transaction, error) {
		var t Transaction
		err := row.Scan(&t.ID, &t.Type, &t.Amount, &t.Description, &t.Category, &t.OccurredAt)
		return t, err
	})
}

func (s *Store) FindByID(ctx context.Context, userID, txID string) (Transaction, error) {
	var t Transaction
	err := s.db.QueryRow(ctx, `SELECT t.id, t.type, t.amount, t.description, c.name, t.occurred_at
		FROM transaction_svc.transactions t JOIN transaction_svc.categories c ON c.id = t.category_id
		WHERE t.id = $1 AND t.user_id = $2 AND t.deleted_at IS NULL`, txID, userID,
	).Scan(&t.ID, &t.Type, &t.Amount, &t.Description, &t.Category, &t.OccurredAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, ErrNotFound
	}
	return t, err
}

// Delete soft-deletes one transaction.
func (s *Store) Delete(ctx context.Context, userID, txID string) error {
	tag, err := s.db.Exec(ctx, `
		UPDATE transaction_svc.transactions SET deleted_at = now()
		WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL`, txID, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteByMessage deletes the transactions from one message (Batalkan button, FR-13).
func (s *Store) DeleteByMessage(ctx context.Context, userID, sourceMessageID string) (int64, error) {
	tag, err := s.db.Exec(ctx, `
		UPDATE transaction_svc.transactions SET deleted_at = now()
		WHERE user_id = $1 AND source_message_id = $2 AND deleted_at IS NULL`, userID, sourceMessageID)
	return tag.RowsAffected(), err
}

// DeleteLast deletes the latest transaction created within UndoWindow (FR-15).
func (s *Store) DeleteLast(ctx context.Context, userID string) (Transaction, error) {
	var t Transaction
	err := s.db.QueryRow(ctx, `
		UPDATE transaction_svc.transactions t SET deleted_at = now()
		FROM transaction_svc.categories c
		WHERE c.id = t.category_id AND t.id = (
			SELECT id FROM transaction_svc.transactions
			WHERE user_id = $1 AND deleted_at IS NULL AND created_at > $2
			ORDER BY created_at DESC LIMIT 1
		)
		RETURNING t.id, t.type, t.amount, t.description, c.name, t.occurred_at`,
		userID, time.Now().Add(-UndoWindow),
	).Scan(&t.ID, &t.Type, &t.Amount, &t.Description, &t.Category, &t.OccurredAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, ErrNotFound
	}
	return t, err
}

// FindRecent returns the latest transactions as context for corrections.
func (s *Store) FindRecent(ctx context.Context, userID string, limit int) ([]parser.RecentTransaction, error) {
	rows, err := s.db.Query(ctx, `
		SELECT t.id, t.description, t.amount, c.name, t.occurred_at
		FROM transaction_svc.transactions t
		JOIN transaction_svc.categories c ON c.id = t.category_id
		WHERE t.user_id = $1 AND t.deleted_at IS NULL
		ORDER BY t.created_at DESC LIMIT $2`, userID, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (parser.RecentTransaction, error) {
		var t parser.RecentTransaction
		err := r.Scan(&t.ID, &t.Description, &t.Amount, &t.Category, &t.OccurredAt)
		return t, err
	})
}

// DeleteAllForUser permanently deletes all of a user's transactions (FR-03).
func (s *Store) DeleteAllForUser(ctx context.Context, userID string) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM transaction_svc.transactions WHERE user_id = $1`, userID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM transaction_svc.categories WHERE user_id = $1`, userID)
		return err
	})
}
