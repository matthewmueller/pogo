package postgres

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/matthewmueller/pogo"
)

func Dial(ctx context.Context, log *slog.Logger, dsn string) (*Client, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, err
	}

	if err := pool.Ping(ctx); err != nil {
		return nil, err
	}
	return &Client{pool, log.With("client", "postgres")}, nil
}

type Client struct {
	db  *pgxpool.Pool
	log *slog.Logger
}

var _ pogo.Client = (*Client)(nil)

func (c *Client) Close() error {
	c.db.Close()
	return nil
}
