package config

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var environmentName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

type Manifest struct {
	file         string
	bytes, nodes int
	environments map[string]environment
}

type environment struct {
	imports, layers []string
	host            []hostMapping
	options         EnvironmentOptions
}

// EnvironmentOptions are taken from the selected environment.
type EnvironmentOptions struct {
	Schema  string
	Exports map[string]string
	Inherit []string
}

type hostMapping struct {
	path []string
	name string
}

// LoadManifest reads a TOML manifest and validates all environment definitions.
func LoadManifest(file string) (*Manifest, error) {
	if file == "" {
		return nil, fileError("read manifest", file, errors.New("missing filename"))
	}
	if !filepath.IsAbs(file) {
		cwd, err := os.Getwd()
		if err != nil {
			return nil, fileError("locate manifest", file, errors.New("cannot determine working directory"))
		}
		file = strings.TrimSuffix(cwd, "/") + "/" + strings.TrimPrefix(file, "./")
	}
	data, err := readFile(file, MaxInputBytes)
	if err != nil {
		return nil, err
	}
	root, nodes, err := parseInput(file, data, parseTOML, MaxNodes)
	if err != nil {
		return nil, err
	}
	m := &Manifest{file: file, bytes: len(data), nodes: nodes}
	if err := m.validate(root); err != nil {
		return nil, fileError("validate manifest", file, err)
	}
	return m, nil
}

func (m *Manifest) validate(root Value) error {
	for field := range root.Map {
		if field != "version" && field != "environments" {
			return errors.New("unknown root field")
		}
	}
	version := root.Map["version"]
	if version.Kind != Int || version.Int != 1 {
		return errors.New("version must be the integer 1")
	}
	envs := root.Map["environments"]
	if envs.Kind != Map || len(envs.Map) == 0 {
		return errors.New("environments must be a map with at least one environment")
	}
	m.environments = make(map[string]environment, len(envs.Map))
	names := slices.Sorted(maps.Keys(envs.Map))
	for i, name := range names {
		if !environmentName.MatchString(name) {
			return errors.New("invalid environment name")
		}
		env, err := m.validateEnvironment(envs.Map[name])
		if err != nil {
			return fmt.Errorf("environment %d (name order): %w", i+1, err)
		}
		m.environments[name] = env
	}
	for i, name := range names {
		for _, imported := range m.environments[name].imports {
			if _, ok := m.environments[imported]; !ok {
				return fmt.Errorf("environment %d (name order): import does not name a defined environment", i+1)
			}
		}
	}
	return nil
}

func (m *Manifest) validateEnvironment(v Value) (environment, error) {
	var env environment
	if v.Kind != Map {
		return env, errors.New("environment must be a map")
	}
	for _, field := range slices.Sorted(maps.Keys(v.Map)) {
		value := v.Map[field]
		var err error
		switch field {
		case "imports":
			env.imports, err = stringList(value)
			if err == nil {
				for _, name := range env.imports {
					if !environmentName.MatchString(name) {
						err = errors.New("invalid imported environment name")
						break
					}
				}
			}
		case "layers":
			env.layers, err = stringList(value)
			if err == nil {
				for i, path := range env.layers {
					if !validLocalPath(path) || parserFor(path) == nil {
						err = errors.New("expected a local file with a supported layer extension")
						break
					}
					env.layers[i] = m.localPath(path)
				}
			}
		case "schema":
			if value.Kind != String || !validLocalPath(value.String) {
				err = errors.New("expected a local file path")
			} else {
				env.options.Schema = m.localPath(value.String)
			}
		case "inherit":
			env.options.Inherit, err = stringList(value)
			if err == nil {
				for _, name := range env.options.Inherit {
					if !envName.MatchString(name) {
						err = errors.New("invalid environment variable name")
						break
					}
				}
			}
		case "exports":
			env.options.Exports, err = validateExports(value)
		case "host":
			env.host, err = validateHost(value)
		default:
			return env, errors.New("unknown environment field")
		}
		if err != nil {
			return env, fmt.Errorf("%s: %w", field, err)
		}
	}
	return env, nil
}

func stringList(v Value) ([]string, error) {
	if v.Kind != Array {
		return nil, errors.New("expected an array of strings")
	}
	result := make([]string, 0, len(v.Array))
	for _, item := range v.Array {
		if item.Kind != String {
			return nil, errors.New("expected an array of strings")
		}
		result = append(result, item.String)
	}
	return result, nil
}

func validLocalPath(path string) bool {
	return path != "" && !strings.ContainsRune(path, 0) && !strings.Contains(path, "://")
}

func (m *Manifest) localPath(path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	// Leave ".." for the kernel: an earlier component may be a symlink.
	return m.file[:strings.LastIndexByte(m.file, '/')+1] + strings.TrimPrefix(path, "./")
}

func validateExports(v Value) (map[string]string, error) {
	if v.Kind != Map {
		return nil, errors.New("expected a map")
	}
	exports := make(map[string]string, len(v.Map))
	for _, name := range slices.Sorted(maps.Keys(v.Map)) {
		target := v.Map[name]
		if !envName.MatchString(name) {
			return nil, errors.New("invalid export name")
		}
		if target.Kind != String {
			return nil, errors.New("expected a non-root JSON Pointer")
		}
		if _, err := targetPointer(target.String); err != nil {
			return nil, err
		}
		exports[name] = target.String
	}
	return exports, nil
}

func validateHost(v Value) ([]hostMapping, error) {
	if v.Kind != Map {
		return nil, errors.New("expected a map")
	}
	host := make([]hostMapping, 0, len(v.Map))
	for _, target := range slices.Sorted(maps.Keys(v.Map)) {
		name := v.Map[target]
		if name.Kind != String || !envName.MatchString(name.String) {
			return nil, errors.New("invalid host variable name")
		}
		path, err := targetPointer(target)
		if err != nil {
			return nil, err
		}
		// Every slash after the first separates two components. Escapes
		// are canonical, so an encoded ancestor is an exact map key.
		for i := 1; i < len(target); i++ {
			if target[i] == '/' {
				if _, ok := v.Map[target[:i]]; ok {
					return nil, errors.New("overlapping host target paths")
				}
			}
		}
		host = append(host, hostMapping{path: path, name: name.String})
	}
	return host, nil
}

func targetPointer(target string) ([]string, error) {
	if target == "" {
		return nil, errors.New("expected a non-root JSON Pointer")
	}
	if strings.Count(target, "/") >= MaxDepth {
		return nil, errDepth
	}
	return DecodePointer(target)
}
