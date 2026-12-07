package ai

import (
	"bytes"
	"encoding/json"
)

// marshalJSON encodes a request body without escaping <, > and &, so
// text reaches the provider as it was written.
func marshalJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// mustJSON encodes a value built from strings and already-valid JSON,
// which cannot fail; "null" stands in if it ever does.
func mustJSON(v any) json.RawMessage {
	b, err := marshalJSON(v)
	if err != nil {
		return json.RawMessage("null")
	}
	return b
}

// isJSONObject reports whether b is one valid JSON object.
func isJSONObject(b []byte) bool {
	t := bytes.TrimSpace(b)
	return len(t) > 0 && t[0] == '{' && json.Valid(t)
}

// compactJSON removes insignificant whitespace from valid JSON.
func compactJSON(b []byte) json.RawMessage {
	var buf bytes.Buffer
	if json.Compact(&buf, b) != nil {
		return json.RawMessage(b)
	}
	return buf.Bytes()
}

// objectJSON returns tool input as a JSON object: the input itself when it
// is one, "{}" otherwise.
func objectJSON(b json.RawMessage) json.RawMessage {
	if isJSONObject(b) {
		return compactJSON(b)
	}
	return json.RawMessage("{}")
}

// objectSchema returns a tool's input schema, or the schema of an empty
// object when the tool declared none.
func objectSchema(b json.RawMessage) json.RawMessage {
	if isJSONObject(b) {
		return compactJSON(b)
	}
	return json.RawMessage(`{"type":"object","properties":{}}`)
}

// jsonString returns a JSON string's value, or "" for anything else.
func jsonString(b json.RawMessage) string {
	var s string
	if json.Unmarshal(b, &s) != nil {
		return ""
	}
	return s
}
