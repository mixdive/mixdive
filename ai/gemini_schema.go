package ai

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// Gemini reads function parameters as an OpenAPI subset of JSON Schema and
// answers 400 to anything outside it. geminiSchema converts a tool's JSON
// Schema to that subset:
//
//   - keywords outside the subset ($schema, additionalProperties, default,
//     examples, exclusive bounds and the rest) are dropped;
//   - local $ref pointers are inlined, a one-element allOf is merged,
//     oneOf becomes anyOf, const becomes a one-value enum;
//   - a type list such as ["string", "null"] becomes the type plus
//     nullable;
//   - enums are kept only when every value is a string, and formats only
//     where Gemini knows them;
//   - an object with no declared properties, which Gemini refuses below
//     the top level, becomes a string holding JSON. Its path is returned
//     so the arguments Gemini sends can be turned back into an object
//     (geminiFixArgs) before the tool sees them.
//
// A top-level object with no properties converts to nil: the function is
// declared without parameters.
func geminiSchema(raw json.RawMessage) (json.RawMessage, [][]string) {
	var root map[string]any
	if json.Unmarshal(raw, &root) != nil {
		return nil, nil
	}
	c := &geminiConverter{root: root}
	out := c.convert(root, nil, 0)
	if out == nil {
		return nil, nil
	}
	if props, _ := out["properties"].(map[string]any); len(props) == 0 && out["type"] == "object" {
		return nil, nil
	}
	return mustJSON(out), c.jsonPaths
}

type geminiConverter struct {
	root      map[string]any
	jsonPaths [][]string
}

var geminiPassThrough = []string{
	"description", "title", "nullable", "pattern",
	"minimum", "maximum", "minLength", "maxLength",
	"minItems", "maxItems", "minProperties", "maxProperties",
}

var geminiFormats = map[string]map[string]bool{
	"string":  {"enum": true, "date-time": true},
	"number":  {"float": true, "double": true},
	"integer": {"int32": true, "int64": true},
}

const geminiMaxDepth = 12

func (c *geminiConverter) convert(node any, path []string, depth int) map[string]any {
	m, ok := node.(map[string]any)
	if !ok || depth > geminiMaxDepth {
		return nil
	}
	m = c.resolve(m, 0)

	out := map[string]any{}
	for _, k := range geminiPassThrough {
		if v, ok := m[k]; ok {
			out[k] = v
		}
	}

	typ, nullable := schemaType(m)
	if nullable {
		out["nullable"] = true
	}

	if alts := firstList(m, "anyOf", "oneOf"); alts != nil {
		var conv []any
		for _, a := range alts {
			if am, ok := a.(map[string]any); ok && am["type"] == "null" {
				out["nullable"] = true
				continue
			}
			if ca := c.convert(a, nil, depth+1); ca != nil {
				conv = append(conv, ca)
			}
		}
		switch len(conv) {
		case 0:
		case 1:
			for k, v := range conv[0].(map[string]any) {
				if _, set := out[k]; !set {
					out[k] = v
				}
			}
			if t, _ := out["type"].(string); t != "" {
				return out
			}
		default:
			out["anyOf"] = conv
			return out
		}
	}

	if typ == "" {
		switch {
		case m["properties"] != nil:
			typ = "object"
		case m["items"] != nil:
			typ = "array"
		default:
			typ = "string"
		}
	}
	out["type"] = typ

	if f, ok := m["format"].(string); ok && geminiFormats[typ][f] {
		out["format"] = f
	}
	values := []any(nil)
	if e, ok := m["enum"].([]any); ok {
		values = e
	} else if v, ok := m["const"]; ok {
		values = []any{v}
	}
	if len(values) > 0 {
		if allStrings(values) && typ == "string" {
			out["enum"] = values
		} else {
			parts := make([]string, len(values))
			for i, v := range values {
				parts[i] = fmt.Sprint(v)
			}
			appendDescription(out, "One of: "+strings.Join(parts, ", ")+".")
		}
	}

	switch typ {
	case "object":
		props, _ := m["properties"].(map[string]any)
		conv := map[string]any{}
		names := make([]string, 0, len(props))
		for name := range props {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			if p := c.convert(props[name], append(append([]string{}, path...), name), depth+1); p != nil {
				conv[name] = p
			}
		}
		if len(conv) == 0 {
			if depth == 0 {
				return out
			}
			c.jsonPaths = append(c.jsonPaths, append([]string{}, path...))
			delete(out, "format")
			delete(out, "minProperties")
			delete(out, "maxProperties")
			out["type"] = "string"
			appendDescription(out, "Write it as a JSON object.")
			return out
		}
		out["properties"] = conv
		if req, ok := m["required"].([]any); ok {
			var keep []any
			for _, r := range req {
				if s, ok := r.(string); ok && conv[s] != nil {
					keep = append(keep, s)
				}
			}
			if len(keep) > 0 {
				out["required"] = keep
			}
		}
	case "array":
		items := c.convert(m["items"], append(append([]string{}, path...), "[]"), depth+1)
		if items == nil {
			items = map[string]any{"type": "string"}
		}
		out["items"] = items
	}
	return out
}

// resolve inlines a local "$ref" and merges a one-element allOf; keys on
// the node itself win over the referenced schema's.
func (c *geminiConverter) resolve(m map[string]any, depth int) map[string]any {
	if depth > geminiMaxDepth {
		return m
	}
	if ref, ok := m["$ref"].(string); ok {
		var target any
		for _, prefix := range []string{"#/$defs/", "#/definitions/"} {
			if name, ok := strings.CutPrefix(ref, prefix); ok {
				defs, _ := c.root[strings.TrimSuffix(strings.TrimPrefix(prefix, "#/"), "/")].(map[string]any)
				target = defs[name]
			}
		}
		if tm, ok := target.(map[string]any); ok {
			merged := map[string]any{}
			for k, v := range c.resolve(tm, depth+1) {
				merged[k] = v
			}
			for k, v := range m {
				if k != "$ref" {
					merged[k] = v
				}
			}
			m = merged
		}
	}
	if all, ok := m["allOf"].([]any); ok && len(all) == 1 {
		if am, ok := all[0].(map[string]any); ok {
			merged := map[string]any{}
			for k, v := range c.resolve(am, depth+1) {
				merged[k] = v
			}
			for k, v := range m {
				if k != "allOf" {
					merged[k] = v
				}
			}
			m = merged
		}
	}
	return m
}

// schemaType reads "type", which may be a list; "null" in a list becomes
// nullable and the first other type is kept.
func schemaType(m map[string]any) (string, bool) {
	switch t := m["type"].(type) {
	case string:
		if t == "null" {
			return "", true
		}
		return t, false
	case []any:
		typ, nullable := "", false
		for _, e := range t {
			s, _ := e.(string)
			if s == "null" {
				nullable = true
			} else if typ == "" {
				typ = s
			}
		}
		return typ, nullable
	}
	return "", false
}

func firstList(m map[string]any, keys ...string) []any {
	for _, k := range keys {
		if l, ok := m[k].([]any); ok && len(l) > 0 {
			return l
		}
	}
	return nil
}

func allStrings(vs []any) bool {
	for _, v := range vs {
		if _, ok := v.(string); !ok {
			return false
		}
	}
	return true
}

func appendDescription(out map[string]any, s string) {
	if d, _ := out["description"].(string); d != "" {
		out["description"] = strings.TrimRight(d, " ") + " " + s
		return
	}
	out["description"] = s
}

// geminiFixArgs turns the values at the given paths, which the schema
// declared as JSON-in-a-string, back into objects.
func geminiFixArgs(args json.RawMessage, paths [][]string) json.RawMessage {
	if len(paths) == 0 {
		return args
	}
	var v any
	if json.Unmarshal(args, &v) != nil {
		return args
	}
	for _, p := range paths {
		v = fixPath(v, p)
	}
	return mustJSON(v)
}

func fixPath(v any, path []string) any {
	if len(path) == 0 {
		s, ok := v.(string)
		if !ok {
			return v
		}
		var obj map[string]any
		if json.Unmarshal([]byte(s), &obj) == nil {
			return obj
		}
		return v
	}
	if path[0] == "[]" {
		list, ok := v.([]any)
		if !ok {
			return v
		}
		for i := range list {
			list[i] = fixPath(list[i], path[1:])
		}
		return list
	}
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	if child, ok := m[path[0]]; ok {
		m[path[0]] = fixPath(child, path[1:])
	}
	return m
}
