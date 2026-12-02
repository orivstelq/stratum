package config

import (
	"encoding/json"
	"maps"
	"math/big"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

type schemaScope struct {
	root  map[string]any
	base  *url.URL
	draft int
}

type schemaTarget struct {
	object map[string]any
	scope  schemaScope
}

type schemaPolicy struct {
	targets   []schemaTarget
	scopes    map[uintptr]schemaScope
	resources map[string]schemaScope
}

// checkSchemaPolicy examines schema positions, keeping instance-valued
// keywords (such as const and examples) opaque unless addressed as schemas.
func checkSchemaPolicy(doc any) error {
	root, ok := doc.(map[string]any)
	if !ok {
		return nil
	}
	base, _ := url.Parse(schemaLocation)
	p := schemaPolicy{
		scopes:    make(map[uintptr]schemaScope),
		resources: make(map[string]schemaScope),
	}
	if err := p.collect(root, schemaScope{root, base, 2020}, true); err != nil {
		return err
	}
	// The registration URI remains an alias when the root declares an ID.
	p.resources[schemaLocation] = p.targets[0].scope
	for i := 0; i < len(p.targets); i++ {
		target := p.targets[i]
		for _, keyword := range []string{"$ref", "$recursiveRef", "$dynamicRef"} {
			if ref, ok := target.object[keyword].(string); ok {
				if err := p.checkReference(target.scope, ref); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (p *schemaPolicy) collect(value any, scope schemaScope, root bool) error {
	obj, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	// The document and targets keep every map alive for the entire traversal.
	// Map identity lets pointers revisit a schema without copying its path.
	identity := reflect.ValueOf(obj).Pointer()
	if _, seen := p.scopes[identity]; seen {
		return nil
	}
	draft := scope.draft
	if value, exists := obj["$schema"]; exists {
		uri, ok := value.(string)
		if !ok {
			return errSchemaSyntax
		}
		draft = builtinDraft(uri)
		if draft == 0 {
			return errSchemaExternal
		}
	}
	id := "$id"
	if draft == 4 {
		id = "id"
	}
	if raw, ok := obj[id].(string); ok && (draft >= 2019 || obj["$ref"] == nil) {
		base, _, _ := strings.Cut(raw, "#")
		if base != "" {
			uri, err := resolveSchemaURI(scope.base, base)
			if err != nil {
				return errSchemaSyntax
			}
			scope = schemaScope{obj, uri, draft}
			if _, duplicate := p.resources[uri.String()]; duplicate {
				return errSchemaSyntax
			}
			p.resources[uri.String()] = scope
		}
	}
	if root {
		scope.draft = draft
	}
	p.scopes[identity] = scope
	p.targets = append(p.targets, schemaTarget{obj, scope})

	// The library stores cardinality keywords in native ints.
	for _, keyword := range []string{
		"minLength", "maxLength", "minItems", "maxItems", "minProperties",
		"maxProperties", "minContains", "maxContains",
	} {
		if n, ok := obj[keyword].(json.Number); ok {
			value, valid := new(big.Rat).SetString(string(n))
			if !valid || value.IsInt() && value.Num().BitLen() >= strconv.IntSize {
				return errSchemaNumber
			}
		}
	}

	keywords := []string{"definitions", "properties", "patternProperties", "dependencies"}
	arrays := []string{"allOf", "anyOf", "oneOf", "items"}
	single := []string{"not", "items", "additionalItems", "additionalProperties"}
	if scope.draft >= 6 {
		single = append(single, "contains", "propertyNames")
	}
	if scope.draft >= 7 {
		single = append(single, "if", "then", "else")
	}
	if scope.draft >= 2019 {
		keywords = append(keywords, "$defs", "dependentSchemas")
		single = append(single, "unevaluatedItems", "unevaluatedProperties", "contentSchema")
	}
	if scope.draft >= 2020 {
		arrays = append(arrays, "prefixItems")
	}
	for _, keyword := range keywords {
		if entries, ok := obj[keyword].(map[string]any); ok {
			for _, key := range slices.Sorted(maps.Keys(entries)) {
				if err := p.collect(entries[key], scope, false); err != nil {
					return err
				}
			}
		}
	}
	for _, keyword := range arrays {
		if entries, ok := obj[keyword].([]any); ok {
			for _, value := range entries {
				if err := p.collect(value, scope, false); err != nil {
					return err
				}
			}
		}
	}
	for _, keyword := range single {
		if err := p.collect(obj[keyword], scope, false); err != nil {
			return err
		}
	}
	return nil
}

func resolveSchemaURI(base *url.URL, ref string) (*url.URL, error) {
	relative, err := url.Parse(ref)
	if err != nil {
		return nil, err
	}
	resolved := base.ResolveReference(relative)
	if !relative.IsAbs() && base.Opaque != "" {
		resolved.Opaque = base.Opaque
	}
	return resolved, nil
}

func (p *schemaPolicy) checkReference(scope schemaScope, ref string) error {
	base, fragment, _ := strings.Cut(ref, "#")
	if base != "" {
		uri, err := resolveSchemaURI(scope.base, base)
		if err != nil {
			return errSchemaSyntax
		}
		var local bool
		scope, local = p.resources[uri.String()]
		if !local {
			return errSchemaExternal
		}
	}
	fragment, err := url.PathUnescape(fragment)
	if err != nil {
		return errSchemaSyntax
	}
	if !strings.HasPrefix(fragment, "/") {
		// The compiler resolves and validates local anchors.
		return nil
	}
	path, err := DecodePointer(fragment)
	if err != nil {
		return errSchemaSyntax
	}
	var value any = scope.root
	for _, segment := range path {
		switch current := value.(type) {
		case map[string]any:
			if parent, ok := p.scopes[reflect.ValueOf(current).Pointer()]; ok {
				scope = parent
			}
			value = current[segment]
		case []any:
			index, err := strconv.Atoi(segment)
			if err != nil || index < 0 || index >= len(current) || strconv.Itoa(index) != segment {
				return errSchemaSyntax
			}
			value = current[index]
		default:
			return errSchemaSyntax
		}
	}
	return p.collect(value, scope, false)
}

func builtinDraft(uri string) int {
	uri = strings.TrimSuffix(uri, "#")
	host, ok := strings.CutPrefix(uri, "https://")
	if !ok {
		host, ok = strings.CutPrefix(uri, "http://")
		if !ok {
			return 0
		}
	}
	switch host {
	case "json-schema.org/schema", "json-schema.org/draft/2020-12/schema":
		return 2020
	case "json-schema.org/draft/2019-09/schema":
		return 2019
	case "json-schema.org/draft-07/schema":
		return 7
	case "json-schema.org/draft-06/schema":
		return 6
	case "json-schema.org/draft-04/schema":
		return 4
	default:
		return 0
	}
}
