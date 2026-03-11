package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/livebud/cli"
	"github.com/matthewmueller/logs"
	"github.com/matthewmueller/pogo"
	"github.com/matthewmueller/pogo/postgres"
	"github.com/matthewmueller/pogo/postgresgo"
	"github.com/matthewmueller/pogo/sqlite"
	"github.com/matthewmueller/pogo/sqlitego"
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

func scheme(url *dburl.URL) (string, error) {
	switch url.Scheme {
	case "postgres":
		return "postgres", nil
	case "sqlite", "sqlite3":
		return "sqlite", nil
	default:
		return "", fmt.Errorf("unsupported url scheme: %s", url.Scheme)
	}
}

func (c *CLI) dial(ctx context.Context, log *slog.Logger, url *dburl.URL) (pogo.Inspector, error) {
	switch url.Scheme {
	case "postgres":
		return postgres.Dial(ctx, log, url.DSN)
	case "sqlite", "sqlite3":
		return sqlite.Dial(ctx, log, url.DSN)
	default:
		return nil, fmt.Errorf("unsupported url scheme: %s", url.Scheme)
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
		cmd := cli.Command("inspect", "inspect the database schema")
		cmd.Arg("url", "database url").Env("DATABASE_URL").String(&in.Url)
		cmd.Flag("json", "output json").Bool(&in.Json).Default(false)
		cmd.Run(func(ctx context.Context) error {
			return c.Inspect(ctx, in)
		})
	}

	{ // generate <generator> <url>
		in := &Generate{}
		cmd := cli.Command("generate", "generate the database client")
		cmd.Arg("generator", "target generator (e.g. go)").Enum(&in.Language, "go")
		cmd.Arg("url", "database url").Env("DATABASE_URL").String(&in.Url)
		cmd.Flag("outdir", "output directory").String(&in.OutDir).Default("internal/pogo")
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

func (c *CLI) Inspect(ctx context.Context, in *Inspect) error {
	log, err := c.log()
	if err != nil {
		return err
	}
	url, err := dburl.Parse(in.Url)
	if err != nil {
		return err
	}
	catalog, err := c.inspect(ctx, log, url)
	if err != nil {
		return err
	}

	// If --json, print out as JSON
	if in.Json {
		out, err := json.MarshalIndent(catalog, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(c.Stdout, string(out))
		return nil
	}

	// Otherwise print as DDL
	fmt.Fprintln(c.Stdout, catalog)
	return nil
}

func (c *CLI) inspect(ctx context.Context, log *slog.Logger, url *dburl.URL) (*pogo.Catalog, error) {
	client, err := c.dial(ctx, log, url)
	if err != nil {
		return nil, err
	}
	defer client.Close()
	return client.Inspect(ctx)
}

func (c *CLI) resolve(paths ...string) (string, error) {
	abs, err := filepath.Abs(c.Dir)
	if err != nil {
		return "", err
	}
	for _, path := range paths {
		if filepath.IsAbs(path) {
			abs = path
			continue
		}
		abs = filepath.Join(abs, path)
	}
	return abs, nil
}

func generator(log *slog.Logger, scheme, language string) (pogo.Generator, error) {
	switch scheme {
	case "postgres":
		switch language {
		case "go":
			return postgresgo.New(log), nil
		default:
			return nil, fmt.Errorf("unsupported language for %s: %s", scheme, language)
		}
	case "sqlite":
		switch language {
		case "go":
			return sqlitego.New(log), nil
		default:
			return nil, fmt.Errorf("unsupported language for %s: %s", scheme, language)
		}
	default:
		return nil, fmt.Errorf("unsupported scheme: %s", scheme)
	}
}

type Generate struct {
	Language string
	Url      string
	OutDir   string
}

func (c *CLI) Generate(ctx context.Context, in *Generate) error {
	log, err := c.log()
	if err != nil {
		return err
	}
	url, err := dburl.Parse(in.Url)
	if err != nil {
		return err
	}
	scheme, err := scheme(url)
	if err != nil {
		return err
	}
	catalog, err := c.inspect(ctx, log, url)
	if err != nil {
		return err
	}
	outDir, err := c.resolve(in.OutDir)
	if err != nil {
		return err
	}
	generator, err := generator(log, scheme, in.Language)
	if err != nil {
		return err
	}
	files, err := generator.Generate(catalog.Schema(filepath.Base(outDir)))
	if err != nil {
		return err
	}
	for _, file := range files {
		path := filepath.Join(outDir, file.Path)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return err
		}
		if err := os.WriteFile(path, file.Data, 0644); err != nil {
			return err
		}
	}
	return nil
}
