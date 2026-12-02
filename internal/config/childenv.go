package config

import (
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// ChildEnvironment builds an explicit, sorted environment for a prepared tree.
// An empty result is non-nil so process launch does not inherit ambient values.
func ChildEnvironment(root Value, options EnvironmentOptions, snapshot map[string]string) ([]string, error) {
	env := make(map[string]string)
	for _, name := range options.Inherit {
		if !envName.MatchString(name) {
			return nil, errors.New("invalid inherited environment name")
		}
		if value, ok := snapshot[name]; ok {
			env[name] = value
		}
	}

	for _, name := range slices.Sorted(maps.Keys(options.Exports)) {
		if !envName.MatchString(name) {
			return nil, errors.New("invalid export name")
		}
		path, err := targetPointer(options.Exports[name])
		if err != nil {
			return nil, errors.New("invalid export pointer")
		}
		value := root
		for _, key := range path {
			if value.Kind != Map {
				return nil, errors.New("export path traverses a non-map value")
			}
			child, ok := value.Map[key]
			if !ok {
				return nil, errors.New("export path does not exist")
			}
			value = child
		}
		encoded, err := encodeExport(value)
		if err != nil {
			return nil, err
		}
		env[name] = encoded
	}

	names := slices.Sorted(maps.Keys(env))
	remaining := MaxResolutionBytes
	for _, name := range names {
		// Charge each expanded entry before making any NAME=value copies.
		// The separator and the terminating NUL are part of the exec payload.
		if len(name)+2 > remaining || len(env[name]) > remaining-len(name)-2 {
			return nil, errors.New("child environment exceeds 64 MiB")
		}
		remaining -= len(name) + len(env[name]) + 2
		if strings.ContainsRune(env[name], 0) {
			return nil, errors.New("child environment value contains NUL")
		}
	}
	result := make([]string, 0, len(names))
	for _, name := range names {
		result = append(result, name+"="+env[name])
	}
	return result, nil
}

func encodeExport(value Value) (string, error) {
	if value.Reference != "" {
		return "", errors.New("export contains an unresolved reference")
	}
	switch value.Kind {
	case String:
		return value.String, nil
	case Bool:
		return strconv.FormatBool(value.Bool), nil
	case Int:
		return strconv.FormatInt(value.Int, 10), nil
	case Float:
		return strconv.FormatFloat(value.Float, 'g', -1, 64), nil
	default:
		return "", errors.New("export requires a string, boolean, integer, or float")
	}
}
