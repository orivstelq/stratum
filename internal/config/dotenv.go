package config

import (
	"fmt"
	"regexp"
	"strings"
)

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func parseDotenv(l *layer, data []byte) (Value, error) {
	root := Value{Kind: Map, Map: make(map[string]Value), Source: l.source(nil, 0, 0)}
	if err := l.count(1); err != nil {
		return Value{}, err
	}
	rest := string(data)
	for line := 1; rest != ""; line++ {
		raw, tail, newline := strings.Cut(rest, "\n")
		rest = tail
		if newline {
			raw = strings.TrimSuffix(raw, "\r")
		}
		text := strings.Trim(raw, " \t")
		if strings.ContainsRune(text, '\r') {
			return Value{}, fmt.Errorf("line %d: %w", line, errSyntax)
		}
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		name, value, ok := strings.Cut(text, "=")
		name = strings.TrimRight(name, " \t")
		if !ok || !envName.MatchString(name) {
			return Value{}, fmt.Errorf("line %d: %w", line, errSyntax)
		}
		if _, exists := root.Map[name]; exists {
			return Value{}, fmt.Errorf("line %d: %w", line, errDuplicate)
		}
		value = strings.Trim(value, " \t")
		if len(value) > 0 && (value[0] == '\'' || value[0] == '"') {
			closing := strings.IndexByte(value[1:], value[0])
			if closing < 0 || strings.Trim(value[closing+2:], " \t") != "" {
				return Value{}, fmt.Errorf("line %d: %w", line, errSyntax)
			}
			value = value[1 : closing+1]
		}
		if err := l.count(2); err != nil {
			return Value{}, err
		}
		root.Map[name] = Value{
			Kind: String, String: value,
			Source: l.source(childPath(nil, name, false), line, len(raw)-len(strings.TrimLeft(raw, " \t"))+1),
		}
	}
	return root, nil
}
