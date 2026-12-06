package main

import (
	"context"
	"fmt"
	"slices"

	"github.com/spf13/cobra"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func (app *cli) pingCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "ping",
		Short: "Check that the server responds",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return app.withMongo(cmd, func(ctx context.Context, db *mongo.Database, out output) error {
				if err := db.Client().Ping(ctx, nil); err != nil {
					return err
				}
				return out.document(bson.D{{Key: "ok", Value: 1}})
			})
		},
	}
}

func (app *cli) showCommand() *cobra.Command {
	show := &cobra.Command{
		Use:   "show",
		Short: "List databases or collections",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	show.AddCommand(
		&cobra.Command{
			Use:     "dbs",
			Aliases: []string{"databases"},
			Short:   "List accessible databases",
			Args:    cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				return app.withMongo(cmd, func(ctx context.Context, db *mongo.Database, out output) error {
					names, err := db.Client().ListDatabaseNames(ctx, bson.D{})
					if err != nil {
						return err
					}
					return writeNames(out, names)
				})
			},
		},
		&cobra.Command{
			Use:   "collections",
			Short: "List collections in the selected database",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				return app.withMongo(cmd, func(ctx context.Context, db *mongo.Database, out output) error {
					names, err := db.ListCollectionNames(ctx, bson.D{})
					if err != nil {
						return err
					}
					return writeNames(out, names)
				})
			},
		},
	)
	return show
}

func writeNames(out output, names []string) error {
	slices.Sort(names)
	return out.documents(func(emit func(any) error) error {
		for _, name := range names {
			if err := emit(bson.D{{Key: "name", Value: name}}); err != nil {
				return err
			}
		}
		return nil
	})
}

func (app *cli) findCommand() *cobra.Command {
	var limit int64
	cmd := &cobra.Command{Use: "find <collection>", Short: "Find documents in a collection", Args: cobra.ExactArgs(1)}
	filterInput := addJSONInput(cmd, "filter", "query filter")
	sortInput := addJSONInput(cmd, "sort", "sort fields in priority order")
	cmd.Flags().Int64Var(&limit, "limit", 0, "maximum documents (0 returns all matches)")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if limit < 0 {
			return fmt.Errorf("--limit must be zero or positive")
		}
		var filter, sort bson.D
		if err := filterInput.decode(cmd, "{}", '{', &filter); err != nil {
			return err
		}
		if err := sortInput.decode(cmd, "{}", '{', &sort); err != nil {
			return err
		}
		findOptions := options.Find().SetLimit(limit)
		if len(sort) > 0 {
			findOptions.SetSort(sort)
		}
		return app.withMongo(cmd, func(ctx context.Context, db *mongo.Database, out output) error {
			return findDocuments(ctx, db.Collection(args[0]), out, filter, findOptions)
		})
	}
	return cmd
}

func (app *cli) aggregateCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "aggregate <collection>", Short: "Run an aggregation pipeline", Args: cobra.ExactArgs(1)}
	pipelineInput := addJSONInput(cmd, "pipeline", "array of aggregation stages")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		var pipeline mongo.Pipeline
		if err := pipelineInput.decode(cmd, "", '[', &pipeline); err != nil {
			return err
		}
		return app.withMongo(cmd, func(ctx context.Context, db *mongo.Database, out output) error {
			return aggregateDocuments(ctx, db.Collection(args[0]), out, pipeline)
		})
	}
	return cmd
}

func (app *cli) insertCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "insert-one <collection>", Short: "Insert a document", Args: cobra.ExactArgs(1)}
	docInput := addJSONInput(cmd, "document", "document to insert")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		var doc bson.D
		if err := docInput.decode(cmd, "", '{', &doc); err != nil {
			return err
		}
		return app.withMongo(cmd, func(ctx context.Context, db *mongo.Database, out output) error {
			return insertDocument(ctx, db.Collection(args[0]), out, doc)
		})
	}
	return cmd
}

func (app *cli) updateCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "update-one <collection>", Short: "Update a matching document", Args: cobra.ExactArgs(1)}
	filterInput := addJSONInput(cmd, "filter", "filter for the document to update")
	updateInput := addJSONInput(cmd, "update", "update document with operators such as $set")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		var filter, update bson.D
		if err := filterInput.decode(cmd, "", '{', &filter); err != nil {
			return err
		}
		if err := updateInput.decode(cmd, "", '{', &update); err != nil {
			return err
		}
		return app.withMongo(cmd, func(ctx context.Context, db *mongo.Database, out output) error {
			return updateDocument(ctx, db.Collection(args[0]), out, filter, update)
		})
	}
	return cmd
}

func (app *cli) deleteCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "delete-one <collection>", Short: "Delete a matching document", Args: cobra.ExactArgs(1)}
	filterInput := addJSONInput(cmd, "filter", "filter for the document to delete")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		var filter bson.D
		if err := filterInput.decode(cmd, "", '{', &filter); err != nil {
			return err
		}
		return app.withMongo(cmd, func(ctx context.Context, db *mongo.Database, out output) error {
			return deleteDocument(ctx, db.Collection(args[0]), out, filter)
		})
	}
	return cmd
}

func (app *cli) serverCommand() *cobra.Command {
	var cursorMode bool
	cmd := &cobra.Command{Use: "command", Short: "Execute a raw MongoDB database command", Args: cobra.NoArgs}
	bodyInput := addJSONInput(cmd, "body", "command document with the command name as its first key")
	cmd.Flags().BoolVar(&cursorMode, "cursor", false, "iterate results of a command that returns a cursor")
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		var body bson.D
		if err := bodyInput.decode(cmd, "", '{', &body); err != nil {
			return err
		}
		if len(body) == 0 {
			return fmt.Errorf("command body must contain a command name")
		}
		return app.withMongo(cmd, func(ctx context.Context, db *mongo.Database, out output) error {
			if cursorMode {
				cursor, err := db.RunCommandCursor(ctx, body)
				if err != nil {
					return err
				}
				return out.cursor(ctx, cursor)
			}
			doc, err := db.RunCommand(ctx, body).Raw()
			if err != nil {
				return err
			}
			return out.document(doc)
		})
	}
	return cmd
}
