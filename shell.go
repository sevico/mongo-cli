package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/spf13/cobra"
)

var errExitShell = errors.New("exit shell")

func (app *cli) useCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "use <database>",
		Short: "Switch the current database",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			if args[0] == "" {
				return fmt.Errorf("database name cannot be empty")
			}
			app.active.database = args[0]
			return nil
		},
	}
}

func exitCommand() *cobra.Command {
	return &cobra.Command{
		Use:     "exit",
		Aliases: []string{"quit"},
		Short:   "Leave the MongoDB shell",
		Args:    cobra.NoArgs,
		RunE:    func(*cobra.Command, []string) error { return errExitShell },
	}
}

func (app *cli) shellCommand(interactive bool) *cobra.Command {
	return &cobra.Command{
		Use:   "shell",
		Short: "Open an interactive MongoDB session",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := app.connect()
			if err != nil {
				return err
			}
			defer s.close()
			pingCtx, cancel := context.WithTimeout(cmd.Context(), app.timeout)
			err = s.client.Ping(pingCtx, nil)
			cancel()
			if err != nil {
				return fmt.Errorf("shell ping: %w", err)
			}
			cfg := app.config
			cfg.database = ""
			cfg.uri = ""
			if interactive && !cmd.Flags().Changed("output") {
				cfg.format = "pretty"
			}
			return runShell(cmd, s, cfg, interactive)
		},
	}
}

func runShell(cmd *cobra.Command, s *session, cfg config, interactive bool) error {
	ctx, cancel := context.WithCancel(cmd.Context())
	defer cancel()
	lines := shellLines(ctx, cmd.InOrStdin())
	var pending strings.Builder
	app := &cli{config: cfg, active: s}
	if interactive {
		fmt.Fprintln(cmd.ErrOrStderr(), "MongoDB shell. Try db.collection.find({}) or type help.")
	}
	for {
		if interactive {
			if pending.Len() > 0 {
				fmt.Fprint(cmd.ErrOrStderr(), "... ")
			} else {
				fmt.Fprintf(cmd.ErrOrStderr(), "%s> ", s.database)
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case input, ok := <-lines:
			if !ok {
				if pending.Len() > 0 && ctx.Err() == nil {
					return errIncompleteExpression
				}
				return ctx.Err()
			}
			if input.err != nil {
				return input.err
			}
			var err error
			if pending.Len() > 0 || startsCollectionExpression(input.line) {
				pending.WriteString(strings.TrimPrefix(input.line, "\uFEFF"))
				var expr collectionExpression
				expr, err = parseCollectionExpression(pending.String())
				if errors.Is(err, errIncompleteExpression) {
					continue
				}
				pending.Reset()
				if err == nil {
					err = app.withMongo(cmd, expr.run)
				}
			} else {
				err = runShellSubcommand(ctx, cmd, s, cfg, input.line)
			}
			if errors.Is(err, errExitShell) {
				return nil
			}
			if err != nil {
				if !interactive || ctx.Err() != nil {
					return err
				}
				fmt.Fprintln(cmd.ErrOrStderr(), "error:", err)
			}
		}
	}
}

func runShellSubcommand(ctx context.Context, cmd *cobra.Command, s *session, cfg config, line string) error {
	args, err := splitShellLine(line)
	if err != nil || len(args) == 0 {
		return err
	}
	lineCommand := newRoot(cfg, s, false)
	lineCommand.SetArgs(args)
	lineCommand.SetOut(cmd.OutOrStdout())
	lineCommand.SetErr(cmd.ErrOrStderr())
	return lineCommand.ExecuteContext(ctx)
}

type shellLine struct {
	line string
	err  error
}

func shellLines(ctx context.Context, in io.Reader) <-chan shellLine {
	lines := make(chan shellLine)
	go func() {
		defer close(lines)
		reader := bufio.NewReader(in)
		for {
			line, err := reader.ReadString('\n')
			if line != "" {
				select {
				case lines <- shellLine{line: line}:
				case <-ctx.Done():
					return
				}
			}
			if err != nil {
				if !errors.Is(err, io.EOF) {
					select {
					case lines <- shellLine{err: err}:
					case <-ctx.Done():
					}
				}
				return
			}
		}
	}()
	return lines
}

// JSON values are parsed as single arguments so their quotes reach the BSON decoder.
func splitShellLine(line string) ([]string, error) {
	var args []string
	line = strings.TrimSpace(strings.TrimPrefix(line, "\uFEFF"))
	for line != "" {
		var prefix, arg string
		if strings.HasPrefix(line, "--") {
			index := strings.IndexFunc(line, func(r rune) bool { return r == '=' || unicode.IsSpace(r) })
			if index >= 0 && line[index] == '=' && len(line) > index+1 && strings.ContainsRune("{[\"'", rune(line[index+1])) {
				prefix, line = line[:index+1], line[index+1:]
			}
		}
		switch line[0] {
		case '{', '[':
			decoder := json.NewDecoder(strings.NewReader(line))
			var raw json.RawMessage
			if err := decoder.Decode(&raw); err != nil {
				return nil, fmt.Errorf("invalid JSON argument: %w", err)
			}
			arg, line = string(raw), line[decoder.InputOffset():]
		case '\'', '"':
			end := strings.IndexByte(line[1:], line[0])
			if end < 0 {
				return nil, fmt.Errorf("unterminated quoted argument")
			}
			arg, line = line[1:1+end], line[2+end:]
		default:
			end := strings.IndexFunc(line, unicode.IsSpace)
			if end < 0 {
				end = len(line)
			}
			arg, line = line[:end], line[end:]
		}
		if line != "" {
			r, _ := utf8.DecodeRuneInString(line)
			if !unicode.IsSpace(r) {
				return nil, fmt.Errorf("separate arguments with whitespace")
			}
		}
		args = append(args, prefix+arg)
		line = strings.TrimLeftFunc(line, unicode.IsSpace)
	}
	return args, nil
}
