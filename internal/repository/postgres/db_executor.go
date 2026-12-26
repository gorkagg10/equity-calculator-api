package postgres

import (
	"context"
	"database/sql"
)

type dbExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

var (
	_ dbExecutor = (*sql.DB)(nil)
	_ dbExecutor = (*sql.Tx)(nil)
)
