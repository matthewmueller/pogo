package postgres

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/matthewmueller/pogo/internal/registry"
)

func Dial(ctx context.Context, log *slog.Logger, dsn string) (*Inspector, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		return nil, err
	}
	return &Inspector{
		pool,
		log.With("db", "postgres"),
		registry.New(),
	}, nil
}
