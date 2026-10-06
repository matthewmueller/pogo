package cli

import (
	"bytes"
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
	"github.com/matthewmueller/pogo/internal/lint"
	"github.com/matthewmueller/pogo/postgres"
	"github.com/matthewmueller/pogo/postgresgo"
	"github.com/matthewmueller/pogo/sqlite"
	"github.com/matthewmueller/pogo/sqlitego"
	"github.com/xo/dburl"
	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/checker"
	"golang.org/x/tools/go/packages"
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

// scheme of the database url. It switches on the driver, so aliases like
// postgresql:// and pg:// work too.
func scheme(url *dburl.URL) (string, error) {
	switch url.Driver {
	case "postgres":
		return "postgres", nil
	case "sqlite3":
		return "sqlite", nil
	default:
		return "", fmt.Errorf("unsupported url scheme: %s", url.Scheme)
	}
}

func (c *CLI) dial(ctx context.Context, log *slog.Logger, url *dburl.URL) (pogo.Inspector, error) {
	scheme, err := scheme(url)
	if err != nil {
		return nil, err
	}
	if scheme == "sqlite" {
		return sqlite.Dial(ctx, log, url.DSN)
	}
	return postgres.Dial(ctx, log, url.DSN)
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

	{ // lint [patterns...]
		in := &Lint{}
		cmd := cli.Command("lint", "report association fields read from rows that didn't include them")
		cmd.Args("patterns", "package patterns (e.g. ./...)").Optional().Strings(&in.Patterns)
		cmd.Run(func(ctx context.Context) error {
			return c.Lint(ctx, in)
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
	files, err := generator.Generate(filepath.Base(outDir), catalog)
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
	return removeStale(outDir, files)
}

// header starts every file that pogo generates
const header = "// Code generated by pogo. DO NOT EDIT."

// removeStale removes files that pogo generated before but not this time, like
// the file of a dropped table. Files that pogo didn't generate are kept.
func removeStale(outDir string, files []*pogo.File) error {
	generated := make(map[string]bool, len(files))
	for _, file := range files {
		generated[filepath.Join(outDir, file.Path)] = true
	}
	entries, err := os.ReadDir(outDir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		path := filepath.Join(outDir, entry.Name())
		if entry.IsDir() || generated[path] || filepath.Ext(path) != ".go" {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !bytes.HasPrefix(data, []byte(header)) {
			continue
		}
		if err := os.Remove(path); err != nil {
			return err
		}
	}
	return nil
}

type Lint struct {
	Patterns []string
}

// errLint is returned when lint reports problems, so the command fails
var errLint = errors.New("lint: found association fields that weren't included")

// Lint the packages like go vet, printing the problems to stderr
func (c *CLI) Lint(ctx context.Context, in *Lint) error {
	patterns := in.Patterns
	if len(patterns) == 0 {
		patterns = []string{"."}
	}
	dir, err := c.resolve()
	if err != nil {
		return err
	}
	pkgs, err := packages.Load(&packages.Config{
		Context: ctx,
		Mode:    packages.LoadAllSyntax,
		Dir:     dir,
		Env:     c.Env,
		Tests:   true,
	}, patterns...)
	if err != nil {
		return err
	}
	var errs []error
	packages.Visit(pkgs, nil, func(pkg *packages.Package) {
		for _, err := range pkg.Errors {
			errs = append(errs, err)
		}
	})
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	graph, err := checker.Analyze([]*analysis.Analyzer{lint.Analyzer}, pkgs, nil)
	if err != nil {
		return err
	}
	if err := graph.PrintText(c.Stderr, -1); err != nil {
		return err
	}
	for _, action := range graph.Roots {
		if len(action.Diagnostics) > 0 {
			return errLint
		}
	}
	return nil
}
