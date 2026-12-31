package db

import (
	"context"
	"database/sql"
)

// sqlExecQuerier is the minimal exec/query surface shared by helpers that run
// either against the pool or inside a transaction.
type sqlExecQuerier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}
