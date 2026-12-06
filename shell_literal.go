package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/dop251/goja/ast"
	"github.com/dop251/goja/token"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// Normalize literals in source order before letting the driver interpret Extended JSON.
func decodeShellLiteral(expression ast.Expression, target any) error {
	var data bytes.Buffer
	if err := writeShellLiteral(&data, expression); err != nil {
		return err
	}
	return bson.UnmarshalExtJSON(data.Bytes(), false, target)
}

func writeShellLiteral(out *bytes.Buffer, expression ast.Expression) error {
	switch value := expression.(type) {
	case *ast.ObjectLiteral:
		return writeShellObject(out, value)
	case *ast.ArrayLiteral:
		out.WriteByte('[')
		for i, entry := range value.Value {
			if i > 0 {
				out.WriteByte(',')
			}
			if err := writeShellLiteral(out, entry); err != nil {
				return err
			}
		}
		out.WriteByte(']')
	case *ast.StringLiteral:
		return writeJSONValue(out, value.Value.String())
	case *ast.BooleanLiteral:
		out.WriteString(strconv.FormatBool(value.Value))
	case *ast.NullLiteral:
		out.WriteString("null")
	case *ast.NumberLiteral, *ast.UnaryExpression:
		number, err := shellNumber(expression)
		if err != nil {
			return err
		}
		out.WriteString(number)
	case *ast.RegExpLiteral:
		return writeJSONValue(out, map[string]any{"$regularExpression": map[string]string{"pattern": value.Pattern, "options": value.Flags}})
	case *ast.CallExpression:
		constructor, ok := value.Callee.(*ast.Identifier)
		if !ok {
			return fmt.Errorf("expected a BSON constructor")
		}
		return writeBSONConstructor(out, constructor.Name.String(), value.ArgumentList)
	case *ast.NewExpression:
		if constructor, ok := value.Callee.(*ast.Identifier); ok && constructor.Name == "Date" {
			return writeBSONConstructor(out, "ISODate", value.ArgumentList)
		}
		return fmt.Errorf("expected new Date(...) or a BSON literal")
	default:
		return fmt.Errorf("expected a literal value")
	}
	return nil
}

func writeShellObject(out *bytes.Buffer, obj *ast.ObjectLiteral) error {
	out.WriteByte('{')
	for i, property := range obj.Value {
		field, ok := property.(*ast.PropertyKeyed)
		if !ok || field.Computed || field.Kind != ast.PropertyKindValue {
			return fmt.Errorf("document fields must use key: value syntax")
		}
		var name string
		switch key := field.Key.(type) {
		case *ast.StringLiteral:
			name = key.Value.String()
		case *ast.NumberLiteral:
			var err error
			name, err = shellNumber(key)
			if err != nil {
				return err
			}
		default:
			return fmt.Errorf("expected a literal document field name")
		}
		if i > 0 {
			out.WriteByte(',')
		}
		if err := writeJSONValue(out, name); err != nil {
			return err
		}
		out.WriteByte(':')
		if err := writeShellLiteral(out, field.Value); err != nil {
			return fmt.Errorf("field %q: %w", name, err)
		}
	}
	out.WriteByte('}')
	return nil
}

func writeJSONValue(out *bytes.Buffer, value any) error {
	encoded, err := json.Marshal(value)
	if err != nil {
		return err
	}
	out.Write(encoded)
	return nil
}

func shellNumber(expression ast.Expression) (string, error) {
	var sign string
	if unary, ok := expression.(*ast.UnaryExpression); ok {
		if unary.Postfix || (unary.Operator != token.PLUS && unary.Operator != token.MINUS) {
			return "", fmt.Errorf("expected a numeric literal")
		}
		if unary.Operator == token.MINUS {
			sign = "-"
		}
		expression = unary.Operand
	}
	number, ok := expression.(*ast.NumberLiteral)
	if !ok {
		return "", fmt.Errorf("expected a numeric literal")
	}
	switch value := number.Value.(type) {
	case int64:
		return sign + strconv.FormatInt(value, 10), nil
	case float64:
		if !math.IsInf(value, 0) && !math.IsNaN(value) {
			return sign + strconv.FormatFloat(value, 'f', -1, 64), nil
		}
	}
	return "", fmt.Errorf("expected a finite number or an explicit BSON numeric constructor")
}

func writeBSONConstructor(out *bytes.Buffer, name string, args []ast.Expression) error {
	var key string
	switch name {
	case "ObjectId":
		key = "$oid"
	case "ISODate":
		key = "$date"
	case "NumberInt":
		key = "$numberInt"
	case "NumberLong":
		key = "$numberLong"
	case "NumberDecimal":
		key = "$numberDecimal"
	default:
		return fmt.Errorf("unsupported BSON constructor %q", name)
	}
	if len(args) == 0 {
		switch name {
		case "ObjectId":
			return writeJSONValue(out, map[string]string{key: bson.NewObjectID().Hex()})
		case "ISODate":
			return writeJSONValue(out, map[string]string{key: time.Now().UTC().Format(time.RFC3339Nano)})
		}
	}
	if len(args) != 1 {
		return fmt.Errorf("%s expects one argument", name)
	}
	if value, ok := args[0].(*ast.StringLiteral); ok {
		text := value.Value.String()
		if name == "ISODate" {
			if date, err := time.Parse(time.DateOnly, text); err == nil {
				text = date.Format(time.RFC3339)
			}
		}
		return writeJSONValue(out, map[string]string{key: text})
	}
	if name == "ObjectId" || name == "ISODate" {
		return fmt.Errorf("%s expects a string", name)
	}
	number, err := shellNumber(args[0])
	if err != nil {
		return fmt.Errorf("%s expects a string or number", name)
	}
	return writeJSONValue(out, map[string]string{key: number})
}
