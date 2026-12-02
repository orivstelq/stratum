// Package config loads and resolves typed configuration layers.
package config

import (
	"slices"
	"strings"
)

type Kind uint8

const (
	Null Kind = iota
	Map
	Array
	String
	Bool
	Int
	Float
)

type SourceKind uint8

const (
	FileSource SourceKind = iota + 1
	HostSource
)

type Source struct {
	Kind         SourceKind
	File         string
	HostVariable string
	// Line and Column are one-based. Zero means unavailable.
	Line, Column int
	path         *pathSegment
}

type pathSegment struct {
	parent *pathSegment
	key    string
}

var pointerEscaper = strings.NewReplacer("~", "~0", "/", "~1")

func EscapePointerSegment(key string) string {
	return pointerEscaper.Replace(key)
}

func (s Source) Pointer() string {
	var parts [MaxDepth]string
	i := len(parts)
	for p := s.path; p != nil; p = p.parent {
		i--
		parts[i] = EscapePointerSegment(p.key)
	}
	if i == len(parts) {
		return ""
	}
	return "/" + strings.Join(parts[i:], "/")
}

// Value carries only the payload corresponding to Kind. Values inside an
// array share its pointer because arrays are atomic in pointer traversal.
type Value struct {
	Kind   Kind
	Source Source
	Map    map[string]Value
	Array  []Value
	String string
	Bool   bool
	Int    int64
	Float  float64

	// Reference names the referenced environment variable on a recognized
	// file-layer string. Sensitive also covers overrides of references.
	Reference string
	Sensitive bool
	previous  []Value
}

// WalkTerminals visits values in lexical order of their escaped pointers.
// Arrays and empty maps are terminals.
func (v Value) WalkTerminals(visit func(Value)) {
	if v.Kind != Map || len(v.Map) == 0 {
		visit(v)
		return
	}
	type child struct {
		order string
		value Value
	}
	children := make([]child, 0, len(v.Map))
	for key, value := range v.Map {
		order := EscapePointerSegment(key)
		if value.Kind == Map && len(value.Map) != 0 {
			order += "/"
		}
		children = append(children, child{order, value})
	}
	slices.SortFunc(children, func(a, b child) int {
		return strings.Compare(a.order, b.order)
	})
	for _, child := range children {
		child.value.WalkTerminals(visit)
	}
}

// History returns the revisions of a terminal in application order, including
// the winner. A sensitive path marks every revision for redaction.
func (v Value) History() []Value {
	if v.Kind == Map && len(v.Map) > 0 {
		return nil
	}
	winner := v
	winner.previous = nil
	history := append(slices.Clone(v.previous), winner)
	if v.Sensitive {
		for i := range history {
			history[i].Sensitive = true
		}
	}
	return history
}
