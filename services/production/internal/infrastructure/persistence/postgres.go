// Package persistence はProductionサービスが所有するPostgreSQLを扱う。
package persistence

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"

	"github.com/townseed/townseed/services/production/internal/application"
	"github.com/townseed/townseed/services/production/migrations"
)

// Open は接続プールを作る。データベースが未起動でも成功し、接続は初回利用時に行われる。
func Open(ctx context.Context, databaseURL string) (*pgxpool.Pool, error) {
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		// 元のエラーには接続文字列が含まれうるため、ログに出ないよう包まない。
		return nil, errors.New("DATABASE_URL is invalid")
	}
	return pool, nil
}

// Migrate は未適用のマイグレーションを適用する。同時に起動しても1つずつ実行される。
func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return err
	}
	db := stdlib.OpenDBFromPool(pool)
	defer db.Close()
	provider, err := goose.NewProvider(goose.DialectPostgres, db, migrations.Files, goose.WithSessionLocker(locker))
	if err != nil {
		return err
	}
	if _, err := provider.Up(ctx); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	return nil
}

// Store は application.Store をPostgreSQLで実装する。
type Store struct{ pool *pgxpool.Pool }

func NewStore(pool *pgxpool.Pool) *Store { return &Store{pool} }

// InTx はfnを1つのトランザクションで実行し、エラーならすべて取り消す。
func (s *Store) InTx(ctx context.Context, fn func(application.Tx) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return fn(transaction{tx}) })
}

type transaction struct{ tx pgx.Tx }
