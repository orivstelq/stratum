package config

import (
	"maps"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"github.com/pelletier/go-toml/v2/unstable"
)

func parseTOML(l *layer, data []byte) (Value, error) {
	// The stable decoder loses the distinction between literal zero and a
	// nonzero float rounded to zero. Inspect lexemes with the same parser
	// before decoding, and use the stable decoder for definition validation.
	var parser unstable.Parser
	parser.Reset(data)
	tableDepth := 1
	for parser.NextExpression() {
		expr := parser.Expression()
		switch expr.Kind {
		case unstable.Table, unstable.ArrayTable:
			tableDepth = 1 + tomlKeyLength(expr)
			if expr.Kind == unstable.ArrayTable {
				tableDepth++
			}
			if tableDepth > MaxDepth {
				return Value{}, errDepth
			}
		case unstable.KeyValue:
			if err := checkTOMLValue(expr.Value(), tableDepth+tomlKeyLength(expr)); err != nil {
				return Value{}, err
			}
		}
	}
	if parser.Error() != nil {
		return Value{}, errSyntax
	}
	var decoded map[string]any
	if err := toml.Unmarshal(data, &decoded); err != nil {
		// Errors may include user-defined keys and input excerpts.
		return Value{}, errSyntax
	}
	return tomlValue(l, decoded, nil, false, 1)
}

func tomlKeyLength(n *unstable.Node) int {
	keys := n.Key()
	length := 0
	for keys.Next() {
		length++
	}
	return length
}

func checkTOMLValue(n *unstable.Node, depth int) error {
	if depth > MaxDepth {
		return errDepth
	}
	switch n.Kind {
	case unstable.Float:
		_, err := finiteFloat(strings.ReplaceAll(string(n.Data), "_", ""))
		return err
	case unstable.LocalDate, unstable.LocalTime, unstable.LocalDateTime, unstable.DateTime:
		return errUnsupported
	case unstable.Array, unstable.InlineTable:
		children := n.Children()
		for children.Next() {
			child := children.Node()
			switch child.Kind {
			case unstable.Comment:
				continue
			case unstable.KeyValue:
				if err := checkTOMLValue(child.Value(), depth+tomlKeyLength(child)); err != nil {
					return err
				}
			default:
				if err := checkTOMLValue(child, depth+1); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func tomlValue(l *layer, data any, path *pathSegment, inArray bool, depth int) (Value, error) {
	if err := l.count(depth); err != nil {
		return Value{}, err
	}
	v := Value{Source: l.source(path, 0, 0)}
	switch value := data.(type) {
	case map[string]any:
		v.Kind, v.Map = Map, make(map[string]Value, len(value))
		for _, key := range slices.Sorted(maps.Keys(value)) {
			child, err := tomlValue(l, value[key], childPath(path, key, inArray), inArray, depth+1)
			if err != nil {
				return Value{}, err
			}
			v.Map[key] = child
		}
	case []any:
		v.Kind, v.Array = Array, make([]Value, 0, len(value))
		for _, item := range value {
			child, err := tomlValue(l, item, path, true, depth+1)
			if err != nil {
				return Value{}, err
			}
			v.Array = append(v.Array, child)
		}
	case string:
		v.Kind, v.String = String, value
	case bool:
		v.Kind, v.Bool = Bool, value
	case int64:
		v.Kind, v.Int = Int, value
	case float64:
		v.Kind, v.Float = Float, value
	default:
		return Value{}, errUnsupported
	}
	return v, nil
}
