package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"unicode/utf8"

	"github.com/spf13/cobra"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

type jsonInput struct {
	name   string
	inline string
	file   string
}

func addJSONInput(cmd *cobra.Command, name, description string) *jsonInput {
	input := &jsonInput{name: name}
	cmd.Flags().StringVar(&input.inline, name, "", description+" in Extended JSON")
	cmd.Flags().StringVar(&input.file, name+"-file", "", "UTF-8 file containing the "+description)
	return input
}

func (input *jsonInput) decode(cmd *cobra.Command, fallback string, opening byte, target any) error {
	inlineSet := cmd.Flags().Changed(input.name)
	fileSet := cmd.Flags().Changed(input.name + "-file")
	var data []byte
	switch {
	case inlineSet && fileSet:
		return fmt.Errorf("use either --%s or --%s-file", input.name, input.name)
	case inlineSet:
		data = []byte(input.inline)
	case fileSet:
		var err error
		data, err = os.ReadFile(input.file)
		if err != nil {
			return fmt.Errorf("--%s-file: %w", input.name, err)
		}
	case fallback != "":
		data = []byte(fallback)
	default:
		return fmt.Errorf("provide --%s or --%s-file", input.name, input.name)
	}
	data = bytes.TrimSpace(bytes.TrimPrefix(data, []byte("\uFEFF")))
	if !utf8.Valid(data) || !json.Valid(data) {
		return fmt.Errorf("--%s must contain one valid UTF-8 Extended JSON value", input.name)
	}
	if data[0] != opening {
		if opening == '[' {
			return fmt.Errorf("--%s must contain a JSON array of documents", input.name)
		}
		return fmt.Errorf("--%s must contain a JSON object", input.name)
	}
	if err := bson.UnmarshalExtJSON(data, false, target); err != nil {
		return fmt.Errorf("--%s: %w", input.name, err)
	}
	return nil
}

type output struct {
	writer    io.Writer
	format    string
	canonical bool
}

func (out output) document(doc any) error {
	var data []byte
	var err error
	if out.format == "pretty" {
		data, err = bson.MarshalExtJSONIndent(doc, out.canonical, false, "", "  ")
	} else {
		data, err = bson.MarshalExtJSON(doc, out.canonical, false)
	}
	if err != nil {
		return err
	}
	_, err = out.writer.Write(append(data, '\n'))
	return err
}

func (out output) documents(writeRows func(func(any) error) error) error {
	if out.format == "ndjson" {
		return writeRows(out.document)
	}
	if _, err := io.WriteString(out.writer, "["); err != nil {
		return err
	}
	first := true
	if err := writeRows(func(doc any) error {
		if !first {
			if _, err := io.WriteString(out.writer, ","); err != nil {
				return err
			}
		}
		first = false
		if out.format == "pretty" {
			data, err := bson.MarshalExtJSONIndent(doc, out.canonical, false, "  ", "  ")
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(out.writer, "\n  %s", data)
			return err
		}
		data, err := bson.MarshalExtJSON(doc, out.canonical, false)
		if err != nil {
			return err
		}
		_, err = out.writer.Write(data)
		return err
	}); err != nil {
		return err
	}
	if out.format == "pretty" && !first {
		if _, err := io.WriteString(out.writer, "\n"); err != nil {
			return err
		}
	}
	_, err := io.WriteString(out.writer, "]\n")
	return err
}

func (out output) cursor(ctx context.Context, cursor *mongo.Cursor) error {
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), cleanupTimeout)
		defer cancel()
		_ = cursor.Close(ctx)
	}()
	return out.documents(func(emit func(any) error) error {
		for cursor.Next(ctx) {
			if err := emit(cursor.Current); err != nil {
				return err
			}
		}
		return cursor.Err()
	})
}
