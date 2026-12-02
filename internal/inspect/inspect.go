// Package inspect builds redacted views of resolved configuration.
package inspect

import (
	"errors"
	"iter"

	"github.com/orivstelq/stratum/internal/config"
)

// TypedValue is the inspection payload. Value contains only projected data.
type TypedValue struct {
	Kind      string `json:"kind"`
	Sensitive bool   `json:"sensitive"`
	Value     any    `json:"value"`
}

type Source struct {
	Kind         string `json:"kind"`
	Path         string `json:"path"`
	File         string `json:"file,omitempty"`
	HostVariable string `json:"host_variable,omitempty"`
	Line         int    `json:"line,omitempty"`
	Column       int    `json:"column,omitempty"`
}

type Revision struct {
	TypedValue
	Source Source `json:"source"`
}

type Explanation struct {
	Path string `json:"path"`
	TypedValue
	Winner  Source     `json:"winner"`
	History []Revision `json:"history"`
}

type Change struct {
	Path   string      `json:"path"`
	Change string      `json:"change"`
	Old    *TypedValue `json:"old,omitempty"`
	New    *TypedValue `json:"new,omitempty"`
}

func Explain(root config.Value, pointer string) (Explanation, error) {
	if pointer == "" {
		return Explanation{}, errors.New("explain requires a non-root JSON Pointer")
	}
	keys, err := config.DecodePointer(pointer)
	if err != nil {
		return Explanation{}, err
	}
	value := root
	for _, key := range keys {
		if value.Kind == config.Array {
			return Explanation{}, errors.New("cannot traverse an array")
		}
		if value.Kind != config.Map {
			return Explanation{}, errors.New("cannot traverse a scalar")
		}
		child, ok := value.Map[key]
		if !ok {
			return Explanation{}, errors.New("path does not exist")
		}
		value = child
	}
	if value.Kind == config.Map && len(value.Map) > 0 {
		return Explanation{}, errors.New("path is a nonterminal map")
	}
	revisions := value.History()
	history := make([]Revision, 0, len(revisions))
	for _, revision := range revisions {
		history = append(history, Revision{
			TypedValue: project(revision, value.Sensitive),
			Source:     projectSource(revision.Source, pointer),
		})
	}
	return Explanation{
		Path: pointer, TypedValue: project(value, value.Sensitive),
		Winner: projectSource(value.Source, pointer), History: history,
	}, nil
}

// Diff compares terminals in pointer order. Pull one terminal from each tree
// at a time so large shared path prefixes need not be stored for every value.
func Diff(before, after config.Value) iter.Seq[Change] {
	return func(yield func(Change) bool) {
		nextOld, stopOld := iter.Pull(terminals(before))
		defer stopOld()
		nextNew, stopNew := iter.Pull(terminals(after))
		defer stopNew()
		old, hasOld := nextOld()
		new, hasNew := nextNew()
		for hasOld || hasNew {
			var change Change
			switch {
			case !hasNew || hasOld && old.path < new.path:
				value := project(old.value, old.value.Sensitive)
				change = Change{Path: old.path, Change: "removed", Old: &value}
				old, hasOld = nextOld()
			case !hasOld || new.path < old.path:
				value := project(new.value, new.value.Sensitive)
				change = Change{Path: new.path, Change: "added", New: &value}
				new, hasNew = nextNew()
			default:
				if !equal(old.value, new.value) {
					sensitive := old.value.Sensitive || new.value.Sensitive
					a, b := project(old.value, sensitive), project(new.value, sensitive)
					change = Change{Path: old.path, Change: "changed", Old: &a, New: &b}
				}
				old, hasOld = nextOld()
				new, hasNew = nextNew()
			}
			if change.Change != "" && !yield(change) {
				return
			}
		}
	}
}

type terminal struct {
	path  string
	value config.Value
}

func terminals(root config.Value) iter.Seq[terminal] {
	return func(yield func(terminal) bool) {
		root.WalkTerminalsUntil(func(value config.Value) bool {
			return yield(terminal{path: value.Source.Pointer(), value: value})
		})
	}
}

func equal(a, b config.Value) bool {
	if a.Kind != b.Kind {
		return false
	}
	switch a.Kind {
	case config.Null:
		return true
	case config.String:
		return a.String == b.String && a.Reference == b.Reference
	case config.Bool:
		return a.Bool == b.Bool
	case config.Int:
		return a.Int == b.Int
	case config.Float:
		return a.Float == b.Float
	case config.Array:
		if len(a.Array) != len(b.Array) {
			return false
		}
		for i, element := range a.Array {
			if !equal(element, b.Array[i]) {
				return false
			}
		}
	case config.Map:
		if len(a.Map) != len(b.Map) {
			return false
		}
		for key, value := range a.Map {
			other, ok := b.Map[key]
			if !ok || !equal(value, other) {
				return false
			}
		}
	}
	return true
}

var kindNames = [...]string{
	config.Null: "null", config.Map: "map", config.Array: "array", config.String: "string",
	config.Bool: "bool", config.Int: "int", config.Float: "float",
}

const redacted = "<redacted>"

func project(value config.Value, sensitive bool) TypedValue {
	view := TypedValue{Kind: kindNames[value.Kind], Sensitive: sensitive || value.Sensitive}
	if view.Sensitive {
		view.Value = redacted
		return view
	}
	switch value.Kind {
	case config.String:
		view.Value = value.String
	case config.Bool:
		view.Value = value.Bool
	case config.Int:
		view.Value = value.Int
	case config.Float:
		view.Value = value.Float
	case config.Array:
		children := make([]TypedValue, 0, len(value.Array))
		for _, child := range value.Array {
			children = append(children, project(child, false))
		}
		view.Value = children
	case config.Map:
		children := make(map[string]TypedValue, len(value.Map))
		for key, child := range value.Map {
			children[key] = project(child, false)
		}
		view.Value = children
	}
	return view
}

func projectSource(source config.Source, path string) Source {
	if source.Kind == config.HostSource {
		return Source{Kind: "host", HostVariable: source.HostVariable, Path: path}
	}
	return Source{Kind: "file", File: source.File, Path: path, Line: source.Line, Column: source.Column}
}
