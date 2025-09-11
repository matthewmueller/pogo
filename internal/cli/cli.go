package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"

	"github.com/livebud/cli"
	"github.com/matthewmueller/logs"
	"github.com/matthewmueller/pogo"
	"github.com/matthewmueller/pogo/internal/timer"
	"github.com/matthewmueller/pogo/postgres"
	"github.com/matthewmueller/pogo/sqlite"
	"github.com/xo/dburl"
)

func Run() int {
	ctx := context.Background()
	cli := Default()
	if err := cli.Parse(ctx, os.Args[1:]...); err != nil {
		logs.Fatal(err)
		return 1
	}
	return 0
}

func Default() *CLI {
	return &CLI{
		Stdout: os.Stdout,
		Stderr: os.Stderr,
		Stdin:  os.Stdin,
		Env:    os.Environ(),
		Dir:    ".",
	}
}

type CLI struct {
	Stdout io.Writer
	Stderr io.Writer
	Stdin  io.Reader
	Env    []string
	Dir    string

	// Filled in after parsing
	logLevel string
}

func (c *CLI) dial(ctx context.Context, log *slog.Logger, url string) (pogo.Client, error) {
	dburl, err := dburl.Parse(url)
	if err != nil {
		return nil, err
	}
	switch dburl.Scheme {
	case "postgres":
		return postgres.Dial(ctx, log, dburl.DSN)
	case "sqlite", "sqlite3":
		return sqlite.Dial(ctx, log, dburl.DSN)
	default:
		return nil, fmt.Errorf("migrate doesn't support this url scheme: %s", dburl.Scheme)
	}
}

func (c *CLI) log() (*logs.Logger, error) {
	lvl, err := logs.ParseLevel(c.logLevel)
	if err != nil {
		return nil, err
	}
	return logs.New(logs.Filter(lvl, logs.Console(c.Stderr))), nil
}

func (c *CLI) Parse(ctx context.Context, args ...string) error {
	cli := cli.New("pogo", "No frills database migration CLI for Postgres & SQLite")
	cli.Flag("log", "log level").Enum(&c.logLevel, "debug", "info", "warn", "error").Default("info")

	{ // inspect <url>
		in := &Inspect{}
		cmd := cli.Command("inspect", "introspect the database")
		cmd.Arg("url", "database url").Env("DATABASE_URL").String(&in.Url)
		cmd.Flag("json", "output json").Bool(&in.Json).Default(false)
		cmd.Run(func(ctx context.Context) error {
			return c.Inspect(ctx, in)
		})
	}

	{ // generate <url>
		in := &Generate{}
		cmd := cli.Command("generate", "generate the database client")
		cmd.Arg("url", "database url").Env("DATABASE_URL").String(&in.Url)
		cmd.Run(func(ctx context.Context) error {
			return c.Generate(ctx, in)
		})
	}

	// Run the CLI
	if err := cli.Parse(ctx, args...); err != nil {
		if errors.Is(err, context.Canceled) {
			return nil
		}
		return err
	}

	return nil
}

type Inspect struct {
	Url  string
	Json bool
}

func (c *CLI) connect(ctx context.Context, log *slog.Logger, url string) (client pogo.Client, err error) {
	defer timer.Start(log, "connecting to the database").Stop(&err)
	return c.dial(ctx, log, url)
}

func (c *CLI) Inspect(ctx context.Context, in *Inspect) error {
	log, err := c.log()
	if err != nil {
		return err
	}
	client, err := c.connect(ctx, log, in.Url)
	if err != nil {
		return err
	}
	defer client.Close()

	schema, err := client.Inspect(ctx)
	if err != nil {
		return err
	}

	// If --json, print out as JSON
	if in.Json {
		out, err := json.MarshalIndent(schema, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(c.Stdout, string(out))
		return nil
	}

	// Otherwise print as DDL
	fmt.Fprintln(c.Stdout, schema)
	return nil
}

type Generate struct {
	Url string
}

func (c *CLI) Generate(ctx context.Context, in *Generate) error {
	log, err := c.log()
	if err != nil {
		return err
	}
	client, err := c.connect(ctx, log, in.Url)
	if err != nil {
		return err
	}
	defer client.Close()
	return nil
}
