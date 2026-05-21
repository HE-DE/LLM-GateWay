package repo

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/company/llm-gateway/internal/db"
)

type DBTX interface {
	Exec(context.Context, string, ...interface{}) (pgconn.CommandTag, error)
	Query(context.Context, string, ...interface{}) (pgx.Rows, error)
	QueryRow(context.Context, string, ...interface{}) pgx.Row
}

type TxStarter interface {
	Begin(context.Context) (pgx.Tx, error)
}

var ErrTransactionsUnsupported = errors.New("transactions unsupported")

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

func (q *Queries) InTx(ctx context.Context, fn func(*Queries) error) error {
	starter, ok := q.conn.(TxStarter)
	if !ok {
		return ErrTransactionsUnsupported
	}
	tx, err := starter.Begin(ctx)
	if err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback(ctx)
		}
	}()
	if err := fn(New(tx)); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	committed = true
	return nil
}
