package config

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"unicode/utf8"
)

// ErrSecret identifies failures to obtain a usable winning secret value.
var ErrSecret = errors.New("secret resolution failed")

type Verification struct {
	Status string `json:"status"`
	Schema string `json:"schema"`
}

// Verify checks the resolved configuration without obtaining secret values.
func Verify(res Resolution) (Verification, error) {
	if res.Options.Schema == "" {
		return Verification{Status: "ok", Schema: "not_configured"}, nil
	}
	schema, err := loadSchema(res.Options.Schema, res.bytes, res.nodes)
	if err != nil {
		return Verification{}, err
	}
	if !res.Root.WalkTerminalsUntil(func(value Value) bool { return value.Reference == "" }) {
		return Verification{Status: "incomplete", Schema: "incomplete"}, ErrVerificationIncomplete
	}
	if err := validateSchema(schema, res.Root); err != nil {
		return Verification{}, err
	}
	return Verification{Status: "ok", Schema: "validated"}, nil
}

// PrepareRuntime deep-copies winning values, resolves winning references from
// the snapshot, and validates the resulting tree. It omits inspection history.
func PrepareRuntime(res Resolution, snapshot map[string]string) (Value, error) {
	remaining := MaxResolutionBytes - res.bytes
	root, err := runtimeValue(res.Root, snapshot, &remaining)
	if err != nil {
		return Value{}, err
	}
	if res.Options.Schema != "" {
		schema, err := loadSchema(res.Options.Schema, MaxResolutionBytes-remaining, res.nodes)
		if err != nil {
			return Value{}, err
		}
		if err := validateSchema(schema, root); err != nil {
			return Value{}, err
		}
	}
	return root, nil
}

func runtimeValue(value Value, snapshot map[string]string, remaining *int) (Value, error) {
	value.previous = nil
	switch value.Kind {
	case Map:
		children := make(map[string]Value, len(value.Map))
		for _, key := range slices.Sorted(maps.Keys(value.Map)) {
			child, err := runtimeValue(value.Map[key], snapshot, remaining)
			if err != nil {
				return Value{}, err
			}
			children[key] = child
		}
		value.Map = children
	case Array:
		children := make([]Value, len(value.Array))
		for i, item := range value.Array {
			child, err := runtimeValue(item, snapshot, remaining)
			if err != nil {
				return Value{}, err
			}
			children[i] = child
		}
		value.Array = children
	case String:
		if value.Reference != "" {
			actual, ok := snapshot[value.Reference]
			switch {
			case !ok:
				return Value{}, fmt.Errorf("%w: required secret is missing", ErrSecret)
			case len(actual) > *remaining:
				return Value{}, fmt.Errorf("%w: secret values exceed remaining input limit", ErrSecret)
			case !utf8.ValidString(actual):
				return Value{}, fmt.Errorf("%w: secret value is not valid UTF-8", ErrSecret)
			}
			*remaining -= len(actual)
			value.String = actual
			value.Reference = ""
			value.Sensitive = true
		}
	}
	return value, nil
}
