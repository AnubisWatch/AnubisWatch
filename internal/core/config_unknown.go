package core

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// UnknownConfigKeys returns the keys in the config file at path that no
// setting has, such as "security.allow_private_target". They are ignored when
// the file is loaded, so a misspelled setting silently keeps its default.
func UnknownConfigKeys(path string) ([]string, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- the operator's config file
	if err != nil {
		return nil, err
	}
	text := expandEnvVars(string(data))
	doc, err := decodeAny(path, text)
	if err != nil {
		if doc, err = decodeAny(path, expandEnvVarsQuoted(string(data))); err != nil {
			return nil, err
		}
	}
	var unknown []string
	collectUnknownKeys(doc, reflect.TypeOf(Config{}), "", isYAMLPath(path), &unknown)
	sort.Strings(unknown)
	return unknown, nil
}

func decodeAny(path, text string) (doc any, err error) {
	if isYAMLPath(path) {
		err = yaml.Unmarshal([]byte(text), &doc)
	} else {
		err = json.Unmarshal([]byte(text), &doc)
	}
	return doc, err
}

func collectUnknownKeys(doc any, t reflect.Type, prefix string, isYAML bool, unknown *[]string) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch value := doc.(type) {
	case []any:
		if t.Kind() == reflect.Slice || t.Kind() == reflect.Array {
			for i, item := range value {
				collectUnknownKeys(item, t.Elem(), fmt.Sprintf("%s[%d]", prefix, i), isYAML, unknown)
			}
		}
	case map[string]any:
		if t.Kind() == reflect.Map {
			for key, item := range value {
				collectUnknownKeys(item, t.Elem(), joinConfigKey(prefix, key), isYAML, unknown)
			}
			return
		}
		if t.Kind() != reflect.Struct {
			return
		}
		fields := configFields(t, isYAML)
		for key, item := range value {
			name := key
			if !isYAML {
				name = strings.ToLower(key) // encoding/json ignores case
			}
			field, ok := fields[name]
			switch {
			case ok:
				collectUnknownKeys(item, field, joinConfigKey(prefix, key), isYAML, unknown)
			case !strings.HasPrefix(key, "_") && !strings.HasPrefix(key, "x-") && key != "$schema" && key != "<<":
				*unknown = append(*unknown, joinConfigKey(prefix, key))
			}
		}
	}
}

func joinConfigKey(prefix, key string) string {
	if prefix == "" {
		return key
	}
	return prefix + "." + key
}

// configFields maps the names a struct is decoded from to the fields' types.
func configFields(t reflect.Type, isYAML bool) map[string]reflect.Type {
	tag := "json"
	if isYAML {
		tag = "yaml"
	}
	fields := make(map[string]reflect.Type, t.NumField())
	if isYAML && t == reflect.TypeOf(ExtractionRule{}) {
		for _, alias := range []string{"json_path", "header_name", "cookie_name"} { // see its UnmarshalYAML
			fields[alias] = reflect.TypeOf("")
		}
	}
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		name, options, _ := strings.Cut(f.Tag.Get(tag), ",")
		embedded := f.Type
		if embedded.Kind() == reflect.Pointer {
			embedded = embedded.Elem()
		}
		if embedded.Kind() == reflect.Struct && (strings.Contains(options, "inline") || !isYAML && f.Anonymous && name == "") {
			for k, v := range configFields(embedded, isYAML) {
				fields[k] = v
			}
			continue
		}
		if !f.IsExported() || name == "-" {
			continue
		}
		if name == "" {
			name = f.Name
		}
		if !isYAML || f.Tag.Get(tag) == "" {
			name = strings.ToLower(name)
		}
		fields[name] = f.Type
	}
	return fields
}
