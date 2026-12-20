// Package postgres implements application storage using explicit PostgreSQL SQL.
package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/philanton/pdr-test/internal/app"
	"github.com/philanton/pdr-test/internal/trainer"
)

type Store struct{ pool *pgxpool.Pool }
type txStore struct{ tx pgx.Tx }

var _ app.Store = (*Store)(nil)
var _ app.TxStore = (*txStore)(nil)

// New uses the caller-owned pool; startup owns its configuration and closure.
func New(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

func (s *Store) WithinTx(ctx context.Context, fn func(app.TxStore) error) error {
	// pgx owns cleanup on errors and panics. Each callback runs exactly once.
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return fn(&txStore{tx: tx}) })
	return storageError(err)
}

func (s *txStore) Now(ctx context.Context) (time.Time, error) {
	var now time.Time
	err := s.tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now)
	return now, storageError(err)
}

// Advisory locks cover keys with no row yet. Prefixes separate lock namespaces;
// a hash collision only adds serialization. All locks end with the transaction.
func (s *txStore) lockKey(ctx context.Context, key string) error {
	_, err := s.tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "pdr:"+key)
	return storageError(err)
}

func storageError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return trainer.ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505":
			return fmt.Errorf("storage uniqueness: %w: %w", trainer.ErrConflict, err)
		case "22P02":
			return fmt.Errorf("storage input: %w: %w", trainer.ErrInvalid, err)
		case "23502", "23503", "23514":
			return fmt.Errorf("storage constraint: %w: %w", trainer.ErrInvalidState, err)
		}
	}
	return err
}

func optionalID(id string) any {
	if id == "" {
		return nil
	}
	return id
}
func optionalTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t
}

func requireRow(tag pgconn.CommandTag, err error) error {
	if err != nil {
		return storageError(err)
	}
	if tag.RowsAffected() != 1 {
		return trainer.ErrNotFound
	}
	return nil
}
