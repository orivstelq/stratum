package config

import (
	"bytes"
	"fmt"
	"io"
	"regexp"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

var (
	jsonNumber = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?$`)
	// The YAML resolver falls back to string for some overflowing numerals.
	yamlNumber = regexp.MustCompile(`^[+-]?([0-9][0-9_]*(\.[0-9_]*)?|\.[0-9][0-9_]*)([eE][+-]?[0-9][0-9_]*)?$|^[+-]?0([xX][0-9a-fA-F_]+|[oO][0-7_]+|[bB][01_]+)$`)
)

func parseYAML(l *layer, data []byte) (Value, error) {
	// Nodes retain explicit resolved tags, except the standalone ! tag.
	// Directives also disappear. Check the document prologue and node starts.
	lines := yamlLines(data)
	if yamlDirective(data, lines) {
		return Value{}, errUnsupported
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	var doc yaml.Node
	if err := decoder.Decode(&doc); err != nil || len(doc.Content) != 1 {
		return Value{}, errSyntax
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); err != io.EOF {
		return Value{}, errSyntax
	}
	p := yamlParser{layer: l, data: data, lines: lines}
	return p.value(doc.Content[0], nil, false, 1)
}

func yamlDirective(data []byte, lines []int) bool {
	for i, start := range lines {
		end := len(data)
		if i+1 < len(lines) {
			end = lines[i+1]
		}
		line := bytes.TrimPrefix(data[start:end], []byte("\uFEFF"))
		if len(line) > 0 && line[0] == '%' {
			return true
		}
		line = bytes.TrimSpace(line)
		if len(line) > 0 && line[0] != '#' {
			return false
		}
	}
	return false
}

func yamlLines(data []byte) []int {
	start := 0
	if bytes.HasPrefix(data, []byte("\uFEFF")) {
		start = 3
	}
	lines := []int{start}
	for i := start; i < len(data); {
		r, width := utf8.DecodeRune(data[i:])
		i += width
		switch r {
		case '\r':
			if i < len(data) && data[i] == '\n' {
				i++
			}
			lines = append(lines, i)
		case '\n', '\u0085', '\u2028', '\u2029':
			lines = append(lines, i)
		}
	}
	return lines
}

type yamlParser struct {
	*layer
	data  []byte
	lines []int
	// Node positions may coincide (a block map and its first key).
	line, column, offset int
}

func (p *yamlParser) supported(n *yaml.Node) bool {
	if n.Anchor != "" || n.Kind == yaml.AliasNode || n.Style&yaml.TaggedStyle != 0 {
		return false
	}
	if n.Line < 1 || n.Line > len(p.lines) || n.Column < 1 {
		return true
	}
	if p.line != n.Line || p.column > n.Column {
		p.line, p.column, p.offset = n.Line, 1, p.lines[n.Line-1]
	}
	for p.column < n.Column && p.offset < len(p.data) {
		_, width := utf8.DecodeRune(p.data[p.offset:])
		p.offset += width
		p.column++
	}
	return p.offset >= len(p.data) || p.data[p.offset] != '!'
}

func yamlError(n *yaml.Node, err error) error {
	return fmt.Errorf("line %d, column %d: %w", n.Line, n.Column, err)
}

func (p *yamlParser) value(n *yaml.Node, path *pathSegment, inArray bool, depth int) (Value, error) {
	if err := p.count(depth); err != nil {
		return Value{}, yamlError(n, err)
	}
	if !p.supported(n) {
		return Value{}, yamlError(n, errUnsupported)
	}
	v := Value{Source: p.source(path, n.Line, n.Column)}
	switch n.Kind {
	case yaml.MappingNode:
		v.Kind, v.Map = Map, make(map[string]Value)
		for i := 0; i < len(n.Content); i += 2 {
			key := n.Content[i]
			if !p.supported(key) || key.Kind != yaml.ScalarNode || key.Tag != "!!str" ||
				(key.Style == 0 && (jsonNumber.MatchString(key.Value) || yamlNumber.MatchString(key.Value))) {
				return Value{}, yamlError(key, errUnsupported)
			}
			if _, exists := v.Map[key.Value]; exists {
				return Value{}, yamlError(key, errDuplicate)
			}
			child, err := p.value(n.Content[i+1], childPath(path, key.Value, inArray), inArray, depth+1)
			if err != nil {
				return Value{}, err
			}
			v.Map[key.Value] = child
		}
	case yaml.SequenceNode:
		v.Kind = Array
		for _, node := range n.Content {
			child, err := p.value(node, path, true, depth+1)
			if err != nil {
				return Value{}, err
			}
			v.Array = append(v.Array, child)
		}
	case yaml.ScalarNode:
		if n.Style != 0 {
			v.Kind, v.String = String, n.Value
			return v, nil
		}
		switch n.Value {
		case "null", "~":
			v.Kind = Null
		case "true", "false":
			v.Kind, v.Bool = Bool, n.Value == "true"
		default:
			if jsonNumber.MatchString(n.Value) {
				v, err := number(v, n.Value)
				if err != nil {
					return Value{}, yamlError(n, err)
				}
				return v, nil
			}
			if n.Tag != "!!str" || yamlNumber.MatchString(n.Value) {
				return Value{}, yamlError(n, errUnsupported)
			}
			v.Kind, v.String = String, n.Value
		}
	default:
		return Value{}, yamlError(n, errUnsupported)
	}
	return v, nil
}
