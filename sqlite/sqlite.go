package sqlite

import (
	"context"
	"database/sql"
	"log/slog"

	"github.com/matthewmueller/pogo"
	"github.com/mattn/go-sqlite3"
)

func Dial(ctx context.Context, log *slog.Logger, dsn string) (*Client, error) {
	sql.Register("pogo_sqlite3", &sqlite3.SQLiteDriver{})
	db, err := sql.Open("pogo_sqlite3", dsn)
	if err != nil {
		return nil, err
	}
	if err := db.PingContext(ctx); err != nil {
		return nil, err
	}
	return &Client{db, log}, nil
}

type Client struct {
	db  *sql.DB
	log *slog.Logger
}

var _ pogo.Inspector = (*Client)(nil)

func (c *Client) Close() error {
	return c.db.Close()
}

func (c *Client) Inspect(ctx context.Context) (*pogo.Catalog, error) {
	return nil, nil
}

func (c *Client) Generate(ctx context.Context, schema *pogo.Catalog) (files []*pogo.File, err error) {
	return files, nil
}
