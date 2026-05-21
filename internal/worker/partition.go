package worker

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PartitionManager struct {
	pool *pgxpool.Pool
	days int
	now  func() time.Time
}

func NewPartitionManager(pool *pgxpool.Pool, days int, now time.Time) *PartitionManager {
	if days <= 0 {
		days = 7
	}
	return &PartitionManager{
		pool: pool,
		days: days,
		now: func() time.Time {
			return now
		},
	}
}

func NewRuntimePartitionManager(pool *pgxpool.Pool, days int) *PartitionManager {
	if days <= 0 {
		days = 7
	}
	return &PartitionManager{pool: pool, days: days, now: time.Now}
}

func (m *PartitionManager) RunOnce(ctx context.Context) error {
	start := dateOnly(m.now())
	for i := 0; i < m.days; i++ {
		day := start.AddDate(0, 0, i)
		name := pgx.Identifier{fmt.Sprintf("usage_events_%s", day.Format("20060102"))}.Sanitize()
		query := fmt.Sprintf(
			`CREATE TABLE IF NOT EXISTS %s PARTITION OF usage_events FOR VALUES FROM ('%s') TO ('%s')`,
			name,
			day.Format("2006-01-02"),
			day.AddDate(0, 0, 1).Format("2006-01-02"),
		)
		if _, err := m.pool.Exec(ctx, query); err != nil {
			return err
		}
	}
	return nil
}

func dateOnly(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}
