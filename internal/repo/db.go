package repo

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/company/llm-gateway/internal/db"
)

type DBTX interface {
	Exec(context.Context, string, ...interface{}) (pgconn.CommandTag, error)
	Query(context.Context, string, ...interface{}) (pgx.Rows, error)
	QueryRow(context.Context, string, ...interface{}) pgx.Row
}

type Queries struct {
	*db.Queries
	conn DBTX
}

func New(conn DBTX) *Queries {
	return &Queries{
		Queries: db.New(conn),
		conn:    conn,
	}
}
