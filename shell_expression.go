package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/dop251/goja/ast"
	"github.com/dop251/goja/parser"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

var errIncompleteExpression = errors.New("incomplete MongoDB shell expression")

type shellMethod struct {
	name string
	args []ast.Expression
}

type collectionExpression struct {
	collection string
	methods    []shellMethod
}

func startsCollectionExpression(line string) bool {
	line = strings.TrimSpace(strings.TrimPrefix(line, "\uFEFF"))
	rest, ok := strings.CutPrefix(line, "db")
	if !ok {
		return false
	}
	rest = strings.TrimSpace(rest)
	return strings.HasPrefix(rest, ".") || strings.HasPrefix(rest, "[")
}

func parseCollectionExpression(line string) (collectionExpression, error) {
	program, err := parser.ParseFile(nil, "shell", line, parser.IgnoreRegExpErrors, parser.WithDisableSourceMaps)
	if err != nil {
		var parseErrors parser.ErrorList
		if errors.As(err, &parseErrors) && len(parseErrors) > 0 {
			if !slices.ContainsFunc(parseErrors, func(problem *parser.Error) bool {
				return problem.Message != "Unexpected end of input"
			}) {
				return collectionExpression{}, errIncompleteExpression
			}
		}
		return collectionExpression{}, err
	}
	if len(program.Body) != 1 {
		return collectionExpression{}, fmt.Errorf("enter one MongoDB shell expression at a time")
	}
	statement, ok := program.Body[0].(*ast.ExpressionStatement)
	if !ok {
		return collectionExpression{}, fmt.Errorf("expected a MongoDB shell expression")
	}
	var methods []shellMethod
	for expression := statement.Expression; ; {
		call, ok := expression.(*ast.CallExpression)
		if !ok {
			return collectionExpression{}, fmt.Errorf("expected db.<collection>.<method>(...)")
		}
		parent, name := shellMember(call.Callee)
		if parent == nil {
			return collectionExpression{}, fmt.Errorf("expected a collection method call")
		}
		methods = append(methods, shellMethod{name: name, args: call.ArgumentList})
		if collection, ok := shellCollection(parent); ok {
			if collection == "" {
				return collectionExpression{}, fmt.Errorf("collection name cannot be empty")
			}
			slices.Reverse(methods)
			return collectionExpression{collection: collection, methods: methods}, nil
		}
		expression = parent
	}
}

func shellMember(expression ast.Expression) (ast.Expression, string) {
	switch member := expression.(type) {
	case *ast.DotExpression:
		return member.Left, member.Identifier.Name.String()
	case *ast.BracketExpression:
		if name, ok := member.Member.(*ast.StringLiteral); ok {
			return member.Left, name.Value.String()
		}
	}
	return nil, ""
}

func shellCollection(expression ast.Expression) (string, bool) {
	if getter, ok := expression.(*ast.CallExpression); ok {
		parent, name := shellMember(getter.Callee)
		if db, ok := parent.(*ast.Identifier); ok && db.Name == "db" && name == "getCollection" && len(getter.ArgumentList) == 1 {
			if collection, ok := getter.ArgumentList[0].(*ast.StringLiteral); ok {
				return collection.Value.String(), true
			}
		}
		return "", false
	}
	parent, name := shellMember(expression)
	db, ok := parent.(*ast.Identifier)
	return name, ok && db.Name == "db"
}

func (method shellMethod) checkArgs(minimum, maximum int) error {
	if count := len(method.args); minimum <= count && count <= maximum {
		return nil
	}
	if minimum == maximum {
		return fmt.Errorf("%s expects %d argument(s)", method.name, minimum)
	}
	return fmt.Errorf("%s expects %d to %d arguments", method.name, minimum, maximum)
}

func (method shellMethod) document(index int, label string) (bson.D, error) {
	var doc bson.D
	if _, ok := method.args[index].(*ast.ObjectLiteral); !ok {
		return nil, fmt.Errorf("%s %s must be a document", method.name, label)
	}
	if err := decodeShellLiteral(method.args[index], &doc); err != nil {
		return nil, fmt.Errorf("%s %s: %w", method.name, label, err)
	}
	return doc, nil
}

func (method shellMethod) pipeline(index int) (mongo.Pipeline, error) {
	var stages mongo.Pipeline
	if _, ok := method.args[index].(*ast.ArrayLiteral); !ok {
		return nil, fmt.Errorf("%s expects an array of pipeline stages", method.name)
	}
	if err := decodeShellLiteral(method.args[index], &stages); err != nil {
		return nil, fmt.Errorf("%s pipeline: %w", method.name, err)
	}
	return stages, nil
}

func (expr collectionExpression) run(ctx context.Context, db *mongo.Database, out output) error {
	method, chain := expr.methods[0], expr.methods[1:]
	if len(chain) > 0 && method.name != "find" && method.name != "aggregate" {
		return fmt.Errorf("%s does not accept chained methods", method.name)
	}
	collection := db.Collection(expr.collection)
	switch method.name {
	case "find", "findOne":
		return method.find(ctx, collection, out, chain)
	case "aggregate":
		if err := method.checkArgs(1, 1); err != nil {
			return err
		}
		if len(chain) > 0 && (len(chain) != 1 || chain[0].name != "toArray" || len(chain[0].args) != 0) {
			return fmt.Errorf("aggregate supports only toArray() as a chained method")
		}
		pipeline, err := method.pipeline(0)
		if err != nil {
			return err
		}
		return aggregateDocuments(ctx, collection, out, pipeline)
	case "insertOne", "deleteOne":
		if err := method.checkArgs(1, 1); err != nil {
			return err
		}
		doc, err := method.document(0, "argument")
		if err != nil {
			return err
		}
		if method.name == "insertOne" {
			return insertDocument(ctx, collection, out, doc)
		}
		return deleteDocument(ctx, collection, out, doc)
	case "updateOne", "replaceOne":
		return method.update(ctx, collection, out)
	default:
		return fmt.Errorf("unsupported collection method %q", method.name)
	}
}

func (method shellMethod) find(ctx context.Context, collection *mongo.Collection, out output, chain []shellMethod) error {
	if err := method.checkArgs(0, 2); err != nil {
		return err
	}
	filter := bson.D{}
	var projection bson.D
	var err error
	if len(method.args) > 0 {
		filter, err = method.document(0, "filter")
		if err != nil {
			return err
		}
	}
	if len(method.args) == 2 {
		projection, err = method.document(1, "projection")
		if err != nil {
			return err
		}
	}
	if method.name == "findOne" {
		opts := options.FindOne()
		if projection != nil {
			opts.SetProjection(projection)
		}
		doc, err := collection.FindOne(ctx, filter, opts).Raw()
		if errors.Is(err, mongo.ErrNoDocuments) {
			_, err = io.WriteString(out.writer, "null\n")
			return err
		}
		if err != nil {
			return err
		}
		return out.document(doc)
	}
	opts := options.Find()
	if projection != nil {
		opts.SetProjection(projection)
	}
	if err := applyFindChain(opts, chain); err != nil {
		return err
	}
	return findDocuments(ctx, collection, out, filter, opts)
}

func applyFindChain(opts *options.FindOptionsBuilder, chain []shellMethod) error {
	for i, method := range chain {
		switch method.name {
		case "sort":
			if err := method.checkArgs(1, 1); err != nil {
				return err
			}
			doc, err := method.document(0, "order")
			if err != nil {
				return err
			}
			opts.SetSort(doc)
		case "limit", "skip":
			if err := method.checkArgs(1, 1); err != nil {
				return err
			}
			number, numberErr := shellNumber(method.args[0])
			value, intErr := strconv.ParseInt(number, 10, 64)
			if numberErr != nil || intErr != nil || (method.name == "skip" && value < 0) {
				return fmt.Errorf("invalid integer for %s", method.name)
			}
			if method.name == "limit" {
				opts.SetLimit(value)
			} else {
				opts.SetSkip(value)
			}
		case "toArray":
			if len(method.args) != 0 || i != len(chain)-1 {
				return fmt.Errorf("toArray() must be the last call")
			}
		default:
			return fmt.Errorf("unsupported find cursor method %q", method.name)
		}
	}
	return nil
}

func (method shellMethod) update(ctx context.Context, collection *mongo.Collection, out output) error {
	if err := method.checkArgs(2, 3); err != nil {
		return err
	}
	filter, err := method.document(0, "filter")
	if err != nil {
		return err
	}
	var upsert bool
	if len(method.args) == 3 {
		opts, err := method.document(2, "options")
		if err != nil {
			return err
		}
		for _, option := range opts {
			value, ok := option.Value.(bool)
			if option.Key != "upsert" || !ok {
				return fmt.Errorf("%s supports the boolean upsert option", method.name)
			}
			upsert = value
		}
	}
	if _, isArray := method.args[1].(*ast.ArrayLiteral); method.name == "updateOne" && isArray {
		pipeline, err := method.pipeline(1)
		if err != nil {
			return err
		}
		return updateDocument(ctx, collection, out, filter, pipeline, options.UpdateOne().SetUpsert(upsert))
	}
	update, err := method.document(1, "update")
	if err != nil {
		return err
	}
	if method.name == "updateOne" {
		return updateDocument(ctx, collection, out, filter, update, options.UpdateOne().SetUpsert(upsert))
	}
	result, err := collection.ReplaceOne(ctx, filter, update, options.Replace().SetUpsert(upsert))
	if err != nil {
		return err
	}
	return out.updateResult(result)
}
