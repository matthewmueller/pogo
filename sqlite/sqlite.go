package sqlite

import (
	"context"
	"database/sql"
	"log/slog"

	"github.com/matthewmueller/pogo/internal/registry"

	// sqlite driver
	_ "modernc.org/sqlite"
)

func Dial(ctx context.Context, log *slog.Logger, dsn string) (*Inspector, error) {
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return &Inspector{
		db,
		log.With("db", "sqlite"),
		registry.New(),
	}, nil
}
