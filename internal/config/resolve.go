package config

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	MaxResolutionBytes   = 64 << 20
	MaxFileLayers        = 128
	MaxImportDepth       = 64 // The selected environment is level one.
	MaxEnvironmentVisits = 1024
)

var (
	errCumulativeBytes   = errors.New("resolution exceeds 64 MiB of input")
	errCumulativeNodes   = errors.New("resolution exceeds 100000 value nodes")
	errFileLayers        = errors.New("resolution exceeds 128 file layers")
	errImportDepth       = errors.New("import nesting exceeds 64 levels")
	errEnvironmentVisits = errors.New("resolution exceeds 1024 environment visits")
	errImportCycle       = errors.New("environment import cycle")
	errTypeConflict      = errors.New("configuration value type conflict")
	errHostParent        = errors.New("host target parent must be a map")
	errMissingHost       = errors.New("required host variable is missing")
	errHostUTF8          = errors.New("host variable is not valid UTF-8")
	errReference         = errors.New("malformed or unsupported secret reference")
	errArrayReference    = errors.New("secret reference inside an array")
)

type Resolution struct {
	Root         Value
	Options      EnvironmentOptions
	bytes, nodes int
}

// Resolve applies the selected environment using only values in the supplied
// host snapshot. The manifest and snapshot are read-only during resolution.
func (m *Manifest) Resolve(name string, host map[string]string) (Resolution, error) {
	env, ok := m.environments[name]
	if !ok {
		return Resolution{}, fileError("resolve manifest", m.file, errors.New("environment is not defined"))
	}
	r := resolver{
		manifest: m, host: host, active: make(map[string]bool),
		bytes: m.bytes, nodes: m.nodes,
	}
	if err := r.expand(name, 1); err != nil {
		return Resolution{}, fileError("resolve manifest", m.file, err)
	}
	if r.root.Source.Kind == 0 {
		r.root = Value{Kind: Map, Map: make(map[string]Value), Source: Source{Kind: FileSource, File: m.file}}
	}
	return Resolution{
		Root:  r.root,
		bytes: r.bytes, nodes: r.nodes,
		Options: EnvironmentOptions{
			Schema:  env.options.Schema,
			Exports: maps.Clone(env.options.Exports),
			Inherit: slices.Clone(env.options.Inherit),
		},
	}, nil
}

type resolver struct {
	manifest                     *Manifest
	host                         map[string]string
	active                       map[string]bool
	root                         Value
	bytes, nodes, layers, visits int
}

func (r *resolver) expand(name string, depth int) error {
	if r.active[name] {
		return errImportCycle
	}
	if depth > MaxImportDepth {
		return errImportDepth
	}
	r.visits++
	if r.visits > MaxEnvironmentVisits {
		return errEnvironmentVisits
	}
	r.active[name] = true
	defer delete(r.active, name)

	env := r.manifest.environments[name]
	for _, imported := range env.imports {
		if err := r.expand(imported, depth+1); err != nil {
			return err
		}
	}
	for _, file := range env.layers {
		if err := r.applyFile(file); err != nil {
			return err
		}
	}
	for _, mapping := range env.host {
		if err := r.applyHost(mapping); err != nil {
			return fmt.Errorf("map host variable %q: %w", mapping.name, err)
		}
	}
	return nil
}

func (r *resolver) applyFile(file string) error {
	r.layers++
	if r.layers > MaxFileLayers {
		return errFileLayers
	}
	if r.nodes == MaxNodes {
		return errCumulativeNodes
	}
	remaining := MaxResolutionBytes - r.bytes
	data, err := readFile(file, min(remaining, MaxInputBytes))
	if err != nil {
		return err
	}
	if len(data) > remaining {
		return fileError("read layer", file, errCumulativeBytes)
	}
	v, nodes, err := parseInput(file, data, parserFor(file), MaxNodes-r.nodes)
	if err != nil {
		return err
	}
	r.bytes += len(data)
	r.nodes += nodes
	if err := markReferences(&v, false); err != nil {
		return fileError("scan layer", file, err)
	}
	if r.root.Source.Kind == 0 {
		r.root = v
		return nil
	}
	return merge(&r.root, v)
}

func markReferences(v *Value, inArray bool) error {
	switch v.Kind {
	case Map:
		for _, key := range slices.Sorted(maps.Keys(v.Map)) {
			child := v.Map[key]
			if err := markReferences(&child, inArray); err != nil {
				return err
			}
			v.Map[key] = child
		}
	case Array:
		for i := range v.Array {
			if err := markReferences(&v.Array[i], true); err != nil {
				return err
			}
		}
	case String:
		if strings.HasPrefix(v.String, "secret://") {
			if inArray {
				return errArrayReference
			}
			name, ok := strings.CutPrefix(v.String, "secret://env/")
			if !ok || !envName.MatchString(name) {
				return errReference
			}
			v.Reference, v.Sensitive = name, true
		}
	}
	return nil
}

func override(current *Value, incoming Value) {
	previous := *current
	previous.previous = nil
	incoming.previous = append(current.previous, previous)
	incoming.Sensitive = incoming.Sensitive || current.Sensitive
	*current = incoming
}

func merge(current *Value, incoming Value) error {
	if current.Kind != incoming.Kind {
		return fileError("merge layer", incoming.Source.File, errTypeConflict)
	}
	if current.Kind != Map || len(current.Map) == 0 && len(incoming.Map) == 0 {
		override(current, incoming)
		return nil
	}
	if len(current.Map) == 0 {
		// The former empty map ceased to be a terminal.
		*current = incoming
		return nil
	}
	for _, key := range slices.Sorted(maps.Keys(incoming.Map)) {
		child := incoming.Map[key]
		if previous, ok := current.Map[key]; ok {
			if err := merge(&previous, child); err != nil {
				return err
			}
			child = previous
		}
		current.Map[key] = child
	}
	return nil
}

func (r *resolver) applyHost(mapping hostMapping) error {
	s, ok := r.host[mapping.name]
	if !ok {
		return errMissingHost
	}
	if len(s) > MaxResolutionBytes-r.bytes {
		return errCumulativeBytes
	}
	if !utf8.ValidString(s) {
		return errHostUTF8
	}
	r.bytes += len(s)
	source := Source{Kind: HostSource, HostVariable: mapping.name}
	if r.root.Source.Kind == 0 {
		if err := r.countHostNode(); err != nil {
			return err
		}
		r.root = Value{Kind: Map, Map: make(map[string]Value), Source: source}
	}
	return r.insertHost(&r.root, mapping.path, source, s)
}

func (r *resolver) insertHost(parent *Value, path []string, source Source, s string) error {
	key := path[0]
	source.path = childPath(source.path, key, false)
	child, exists := parent.Map[key]
	leaf := len(path) == 1
	if leaf || !exists {
		if err := r.countHostNode(); err != nil {
			return err
		}
	}
	if leaf {
		incoming := Value{Kind: String, String: s, Source: source}
		if exists {
			if child.Kind != String {
				return errTypeConflict
			}
			override(&child, incoming)
		} else {
			child = incoming
		}
	} else {
		if !exists {
			child = Value{Kind: Map, Map: make(map[string]Value), Source: source}
		} else if child.Kind != Map {
			return errHostParent
		}
		if err := r.insertHost(&child, path[1:], source, s); err != nil {
			return err
		}
	}
	if len(parent.Map) == 0 {
		// Replace the empty map storage so earlier terminal revisions stay empty.
		parent.Map = make(map[string]Value)
		parent.previous = nil
		parent.Source = source
		parent.Source.path = source.path.parent
	}
	parent.Map[key] = child
	return nil
}

func (r *resolver) countHostNode() error {
	r.nodes++
	if r.nodes > MaxNodes {
		return errCumulativeNodes
	}
	return nil
}
