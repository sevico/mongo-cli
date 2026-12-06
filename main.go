package main

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"golang.org/x/term"
)

const (
	version        = "0.2.0"
	defaultURI     = "mongodb://127.0.0.1:27017"
	cleanupTimeout = 2 * time.Second
)

type config struct {
	uri       string
	database  string
	timeout   time.Duration
	format    string
	canonical bool
}

type session struct {
	client   *mongo.Client
	database string
}

type cli struct {
	config
	active *session
}

func main() {
	os.Exit(run())
}

func run() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	interactive := term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stderr.Fd()))
	root := newRoot(config{timeout: 10 * time.Second, format: "json"}, nil, interactive)
	if err := root.ExecuteContext(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		if ctx.Err() != nil {
			return 130
		}
		return 1
	}
	return 0
}

func newRoot(cfg config, active *session, interactive bool) *cobra.Command {
	app := &cli{config: cfg, active: active}
	root := &cobra.Command{
		Use:           "mongo-cli",
		Short:         "Query and manage MongoDB from the command line",
		Version:       version,
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
		PersistentPreRunE: app.validateFlags,
	}
	root.CompletionOptions.DisableDefaultCmd = true
	root.SetVersionTemplate("{{.Name}} {{.Version}}\n")
	flags := root.PersistentFlags()
	flags.StringVar(&app.database, "db", cfg.database, "database for this command")
	flags.DurationVar(&app.timeout, "timeout", cfg.timeout, "timeout per database operation")
	flags.StringVar(&app.format, "output", cfg.format, "output format (json, ndjson, pretty)")
	flags.BoolVar(&app.canonical, "canonical", cfg.canonical, "preserve BSON types in Extended JSON output")
	if active == nil {
		flags.StringVar(&app.uri, "uri", "", "MongoDB URI (default MONGODB_URI, then local server)")
		root.AddCommand(app.shellCommand(interactive))
	} else {
		root.Long = "Query MongoDB with shell methods or the commands listed below."
		root.Example = "  db.orders.find({status: 'paid'}).limit(10)\n  db.orders.aggregate([{$match: {status: 'paid'}}])\n  db.orders.insertOne({status: 'new'})"
		root.AddCommand(app.useCommand(), exitCommand())
	}
	root.AddCommand(app.pingCommand(), app.showCommand(), app.findCommand(), app.aggregateCommand(),
		app.insertCommand(), app.updateCommand(), app.deleteCommand(), app.serverCommand())
	return root
}

func (app *cli) validateFlags(_ *cobra.Command, _ []string) error {
	if app.timeout <= 0 {
		return fmt.Errorf("--timeout must be positive")
	}
	switch app.format {
	case "json", "ndjson", "pretty":
		return nil
	default:
		return fmt.Errorf("--output must be json, ndjson, or pretty")
	}
}

func (app *cli) connect() (*session, error) {
	uri := app.uri
	if uri == "" {
		uri = os.Getenv("MONGODB_URI")
	}
	if uri == "" {
		uri = defaultURI
	}
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		return nil, fmt.Errorf("MongoDB connection options: %s", strings.ReplaceAll(err.Error(), uri, "<MongoDB URI>"))
	}
	database := app.database
	if database == "" {
		database = databaseFromURI(uri)
	}
	return &session{client: client, database: database}, nil
}

// The driver validates the URI before this reads its optional database name.
func databaseFromURI(uri string) string {
	_, authority, _ := strings.Cut(uri, "://")
	_, path, _ := strings.Cut(authority, "/")
	name, _, _ := strings.Cut(path, "?")
	if name == "" {
		return "test"
	}
	database, _ := url.QueryUnescape(name)
	return database
}

func (s *session) close() {
	ctx, cancel := context.WithTimeout(context.Background(), cleanupTimeout)
	defer cancel()
	_ = s.client.Disconnect(ctx)
}

func (app *cli) withMongo(cmd *cobra.Command, operation func(context.Context, *mongo.Database, output) error) error {
	ctx, cancel := context.WithTimeout(cmd.Context(), app.timeout)
	defer cancel()
	s := app.active
	if s == nil {
		var err error
		s, err = app.connect()
		if err != nil {
			return err
		}
		defer s.close()
	}
	database := s.database
	if app.database != "" {
		database = app.database
	}
	out := output{writer: cmd.OutOrStdout(), format: app.format, canonical: app.canonical}
	if err := operation(ctx, s.client.Database(database), out); err != nil {
		return fmt.Errorf("%s: %w", cmd.CommandPath(), err)
	}
	return nil
}
