package config

import (
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"unicode/utf8"
)

const (
	MaxInputBytes = 4 << 20
	MaxDepth      = 64      // The root is level one.
	MaxNodes      = 100_000 // Includes the root and array elements, but excludes keys.
)

var (
	errSyntax      = errors.New("invalid syntax")
	errRoot        = errors.New("expected a map at the root")
	errDuplicate   = errors.New("duplicate key or definition")
	errNumber      = errors.New("invalid or out-of-range number")
	errDepth       = errors.New("value nesting exceeds 64 levels")
	errNodes       = errors.New("input exceeds 100000 value nodes")
	errUnsupported = errors.New("unsupported construct")
)

// Load reads one regular file, following symlinks.
func Load(file string) (Value, error) {
	// Nonblocking open prevents a FIFO from blocking before fstat can reject it.
	f, err := os.OpenFile(file, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return Value{}, fileError("read", file, errors.New("cannot open file"))
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return Value{}, fileError("read", file, errors.New("cannot stat file"))
	}
	if !info.Mode().IsRegular() {
		return Value{}, fileError("read", file, errors.New("expected a regular file"))
	}
	data, err := io.ReadAll(io.LimitReader(f, MaxInputBytes+1))
	if err != nil {
		return Value{}, fileError("read", file, errors.New("cannot read file"))
	}
	return Parse(file, data)
}

// Parse decodes one layer using the filename to infer the format.
func Parse(file string, data []byte) (Value, error) {
	var (
		v     Value
		err   error
		parse func(*layer, []byte) (Value, error)
	)
	switch filepath.Ext(file) {
	case ".json":
		parse = parseJSON
	case ".yaml", ".yml":
		parse = parseYAML
	case ".toml":
		parse = parseTOML
	case ".env":
		parse = parseDotenv
	}
	switch {
	case file == "":
		err = errors.New("missing filename")
	case parse == nil:
		err = errors.New("unsupported file extension")
	case len(data) > MaxInputBytes:
		err = errors.New("input exceeds 4 MiB")
	case !utf8.Valid(data):
		err = errors.New("input is not valid UTF-8")
	default:
		v, err = parse(&layer{file: file}, data)
		if err == nil && v.Kind != Map {
			err = errRoot
		}
	}
	if err != nil {
		return Value{}, fileError("parse", file, err)
	}
	return v, nil
}

func fileError(operation, file string, err error) error {
	// Parser errors and input keys never reach this boundary.
	return fmt.Errorf("%s %q: %w", operation, file, err)
}

type layer struct {
	file  string
	nodes int
}

func (l *layer) count(depth int) error {
	if depth > MaxDepth {
		return errDepth
	}
	l.nodes++
	if l.nodes > MaxNodes {
		return errNodes
	}
	return nil
}

func (l *layer) source(path *pathSegment, line, column int) Source {
	return Source{Kind: FileSource, File: l.file, path: path, Line: line, Column: column}
}

func childPath(path *pathSegment, key string, inArray bool) *pathSegment {
	if inArray {
		return path
	}
	return &pathSegment{parent: path, key: key}
}

func number(v Value, literal string) (Value, error) {
	if !strings.ContainsAny(literal, ".eE") {
		n, err := strconv.ParseInt(literal, 10, 64)
		if err != nil {
			return Value{}, errNumber
		}
		v.Kind, v.Int = Int, n
		return v, nil
	}
	n, err := finiteFloat(literal)
	v.Kind, v.Float = Float, n
	return v, err
}

// ParseFloat rounds to binary64, including subnormals. Reject a nonzero
// mantissa rounded all the way to zero, independent of the exponent spelling.
func finiteFloat(literal string) (float64, error) {
	n, err := strconv.ParseFloat(literal, 64)
	if err != nil || math.IsInf(n, 0) || math.IsNaN(n) {
		return 0, errNumber
	}
	if n == 0 {
		mantissa := literal
		if i := strings.IndexAny(literal, "eE"); i >= 0 {
			mantissa = literal[:i]
		}
		if strings.ContainsAny(mantissa, "123456789") {
			return 0, errNumber
		}
	}
	return n, nil
}
