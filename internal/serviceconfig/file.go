// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package serviceconfig layers a service's optional YAML file under its environment.
package serviceconfig

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/knadh/koanf/providers/rawbytes"
	"github.com/knadh/koanf/v2"
	"go.yaml.in/yaml/v3"
)

// Load resolves settings from PREFIX_CONFIG_FILE and the environment before
// returning the service's typed configuration. Prefix includes the trailing
// underscore. Nonempty environment values override file values. Parse must
// read every recognized setting so a misspelled file key can be rejected.
func Load[T any](prefix string, getenv func(string) string, readFile func(string) ([]byte, error), parse func(func(string) string) (T, error)) (T, error) {
	return LoadFile(prefix+"CONFIG_FILE", prefix, getenv, readFile, parse)
}

// LoadFile supports a process whose settings span several prefixes.
// Only keys read by a successful parse are accepted.
func LoadFile[T any](configFileEnv, prefix string, getenv func(string) string, readFile func(string) ([]byte, error), parse func(func(string) string) (T, error), additionalPrefixes ...string) (T, error) {
	path := getenv(configFileEnv)
	if path == "" {
		return parse(getenv)
	}
	var zero T
	values, err := readConfigFile(path, prefix, configFileEnv, readFile, additionalPrefixes...)
	if err != nil {
		return zero, fmt.Errorf("%s: %w", configFileEnv, err)
	}
	used := make(map[string]bool, len(values))
	cfg, err := parse(func(key string) string {
		fileValue, present := values[key]
		if present {
			used[key] = true
		}
		if value := getenv(key); value != "" {
			return value
		}
		return fileValue
	})
	if err != nil {
		return zero, err
	}
	var unknown []string
	for _, key := range slices.Sorted(maps.Keys(values)) {
		if !used[key] {
			unknown = append(unknown, key)
		}
	}
	if len(unknown) > 0 {
		return zero, fmt.Errorf("%s: %q has unknown settings: %s", configFileEnv, path, strings.Join(unknown, ", "))
	}
	return cfg, nil
}

func readConfigFile(path, prefix, configFileEnv string, readFile func(string) ([]byte, error), additionalPrefixes ...string) (map[string]string, error) {
	raw, err := readFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %q: %w", path, err)
	}
	k := koanf.New(".")
	if err := k.Load(rawbytes.Provider(raw), singleDocumentYAML{}); err != nil {
		return nil, fmt.Errorf("parse %q: %w", path, err)
	}
	settings := k.Raw()
	values := make(map[string]string, len(settings))
	for _, key := range slices.Sorted(maps.Keys(settings)) {
		acceptedPrefix := strings.HasPrefix(key, prefix)
		for _, additional := range additionalPrefixes {
			acceptedPrefix = acceptedPrefix || strings.HasPrefix(key, additional)
		}
		if key == configFileEnv || !acceptedPrefix {
			return nil, fmt.Errorf("%q: %q is not a setting for this service", path, key)
		}
		switch value := settings[key].(type) {
		case string, bool, int, int64, uint64, float64:
			values[key] = fmt.Sprint(value)
		default:
			return nil, fmt.Errorf("%q: %q needs a string, number, or boolean scalar", path, key)
		}
	}
	return values, nil
}

// singleDocumentYAML rejects trailing settings.
type singleDocumentYAML struct{}

func (singleDocumentYAML) Unmarshal(raw []byte) (map[string]any, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	var document yaml.Node
	if err := decoder.Decode(&document); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, nil
		}
		return nil, fmt.Errorf("decode YAML: %w", err)
	}
	// yaml.TypeError can include the scalar value. A config path may accidentally
	// point to an enrollment credential or another secret file.
	if len(document.Content) != 1 || document.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("expected a YAML mapping")
	}
	var trailing yaml.Node
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err != nil {
			return nil, fmt.Errorf("decode trailing YAML: %w", err)
		}
		return nil, errors.New("expected a single YAML document")
	}
	var settings map[string]any
	if err := document.Decode(&settings); err != nil {
		return nil, fmt.Errorf("decode YAML settings: %w", err)
	}
	return settings, nil
}

func (singleDocumentYAML) Marshal(settings map[string]any) ([]byte, error) {
	raw, err := yaml.Marshal(settings)
	if err != nil {
		return nil, fmt.Errorf("encode YAML: %w", err)
	}
	return raw, nil
}
