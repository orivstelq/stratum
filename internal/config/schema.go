package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

var (
	errSchemaSyntax   = errors.New("invalid JSON Schema")
	errSchemaExternal = errors.New("external schema references are prohibited")
	errSchemaNumber   = errors.New("schema number exceeds supported limits")
	errSchemaInvalid  = errors.New("configuration does not satisfy schema")

	// ErrVerificationIncomplete means no instance validation was performed.
	ErrVerificationIncomplete = errors.New("schema validation incomplete because secret references are unresolved")
)

const schemaLocation = "https://stratum.invalid/schema.json"

// A schema's JSON numbers keep their lexical representation until the library
// parses them as rationals. This kind never leaves schema loading.
const schemaNumber Kind = 255

func loadSchema(file string, bytesUsed, nodesUsed int) (*jsonschema.Schema, error) {
	remaining := MaxResolutionBytes - bytesUsed
	data, err := readFile(file, min(remaining, MaxInputBytes))
	if err != nil {
		return nil, err
	}
	if len(data) > remaining {
		return nil, fileError("load schema", file, errCumulativeBytes)
	}
	if len(data) > MaxInputBytes {
		return nil, fileError("load schema", file, errors.New("input exceeds 4 MiB"))
	}
	if !utf8.Valid(data) {
		return nil, fileError("load schema", file, errors.New("input is not valid UTF-8"))
	}
	layer := layer{file: file, nodeLimit: MaxNodes - nodesUsed}
	root, err := parseJSONDocument(&layer, data, parseSchemaNumber)
	if err != nil {
		return nil, fileError("parse schema", file, err)
	}
	if root.Kind != Map && root.Kind != Bool {
		return nil, fileError("compile schema", file, errSchemaSyntax)
	}
	doc := schemaJSON(root)
	if err := checkSchemaPolicy(doc); err != nil {
		return nil, fileError("compile schema", file, err)
	}

	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(jsonschema.Draft2020)
	loader := &offlineSchemaLoader{}
	compiler.UseLoader(loader)
	if err := compiler.AddResource(schemaLocation, doc); err != nil {
		return nil, fileError("compile schema", file, errSchemaSyntax)
	}
	schema, err := compiler.Compile(schemaLocation)
	if err != nil {
		if loader.blocked {
			return nil, fileError("compile schema", file, errSchemaExternal)
		}
		// Library errors may quote schema contents, URI identifiers, and regexes.
		return nil, fileError("compile schema", file, errSchemaSyntax)
	}
	return schema, nil
}

type offlineSchemaLoader struct {
	blocked bool
}

func (l *offlineSchemaLoader) Load(string) (any, error) {
	l.blocked = true
	return nil, errSchemaExternal
}

func parseSchemaNumber(v Value, literal string) (Value, error) {
	// A short exponent can request an enormous allocation from math/big.
	mantissa := literal
	if i := strings.IndexAny(literal, "eE"); i >= 0 {
		mantissa = literal[:i]
		exponent, err := strconv.Atoi(literal[i+1:])
		if err != nil || exponent < -4096 || exponent > 4096 {
			return Value{}, errSchemaNumber
		}
	}
	digits := len(mantissa)
	if mantissa[0] == '-' {
		digits--
	}
	if strings.ContainsRune(mantissa, '.') {
		digits--
	}
	if digits > 1024 {
		return Value{}, errSchemaNumber
	}
	v.Kind, v.String = schemaNumber, literal
	return v, nil
}

// schemaJSON converts only instance values, with no provenance or history.
// Exact integer decimal digits are preserved. Fractional binary64 values use
// their shortest round-trip JSON decimal representation.
func schemaJSON(v Value) any {
	switch v.Kind {
	case Map:
		object := make(map[string]any, len(v.Map))
		for key, value := range v.Map {
			object[key] = schemaJSON(value)
		}
		return object
	case Array:
		items := make([]any, len(v.Array))
		for i, value := range v.Array {
			items[i] = schemaJSON(value)
		}
		return items
	case String:
		return v.String
	case Bool:
		return v.Bool
	case Int:
		return v.Int
	case Float:
		if v.Float == math.Trunc(v.Float) {
			return json.Number(strconv.FormatFloat(v.Float, 'f', 0, 64))
		}
		return json.Number(strconv.FormatFloat(v.Float, 'g', -1, 64))
	case schemaNumber:
		return json.Number(v.String)
	default:
		return nil
	}
}

func validateSchema(schema *jsonschema.Schema, root Value) error {
	err := schema.Validate(schemaJSON(root))
	if err == nil {
		return nil
	}
	var validation *jsonschema.ValidationError
	if !errors.As(err, &validation) {
		return errSchemaInvalid
	}
	var path []string
	found := false
	// The compiler's order can depend on map iteration. Select the smallest
	// leaf path, without consulting any keyword-specific error messages.
	var visit func(*jsonschema.ValidationError)
	visit = func(issue *jsonschema.ValidationError) {
		if len(issue.Causes) > 0 {
			for _, cause := range issue.Causes {
				visit(cause)
			}
		} else if !found || slices.Compare(issue.InstanceLocation, path) < 0 {
			found, path = true, issue.InstanceLocation
		}
	}
	visit(validation)
	var pointer strings.Builder
	for _, segment := range path {
		if pointer.Len()+len(segment) > 256 {
			return errSchemaInvalid
		}
		pointer.WriteByte('/')
		pointer.WriteString(EscapePointerSegment(segment))
	}
	return fmt.Errorf("%w at JSON Pointer %q", errSchemaInvalid, pointer.String())
}
