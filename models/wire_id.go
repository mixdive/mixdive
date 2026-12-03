package models

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// WireId is an id as it crosses the wire: every id field of the ingest
// contract — item ids, user ids, model reference ids,
// increment ids, device and session ids — decodes through it, so every path
// normalizes ids identically.
//
// It accepts a JSON string or a JSON number. A number is read as its
// decimal value (IdFromNumber), so a database row id sent as 42 is the same
// id as "42". Both are trimmed of surrounding whitespace: an id stored one
// way and referenced another would split one entity or one person in two.
// null reads as absent; any other JSON type is an error, which fails the
// item exactly as a type mismatch always did.
type WireId string

// UnmarshalJSON implements json.Unmarshaler.
func (w *WireId) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	switch {
	case len(b) == 0 || bytes.Equal(b, []byte("null")):
		return nil
	case b[0] == '"':
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*w = WireId(strings.TrimSpace(s))
		return nil
	case b[0] == '-' || (b[0] >= '0' && b[0] <= '9'):
		*w = WireId(numberId(string(b)))
		return nil
	default:
		return fmt.Errorf("an id must be a string or a number, got %s", firstBytes(b))
	}
}

// String returns the id.
func (w WireId) String() string { return string(w) }

// numberId reads a JSON number literal as an id. A plain integer literal is
// kept digit for digit — no float round-trip, so ids beyond 2^53 survive —
// and anything else (a fraction, an exponent) goes through its float value.
func numberId(lit string) string {
	digits := strings.TrimPrefix(lit, "-")
	if digits != "" && strings.Trim(digits, "0123456789") == "" {
		return lit
	}
	f, err := strconv.ParseFloat(lit, 64)
	if err != nil {
		return lit
	}
	return IdFromNumber(f)
}

// IdFromNumber reads a decoded JSON number as an id: a whole number prints
// without a fraction (1001, not 1001.0 or 1.001e+03), anything else with the
// shortest decimal that round-trips. Used for numbers that were decoded as
// float64 before anyone knew they were ids — an event property linked to a
// model — so they agree with what WireId makes of the same literal.
// Whole numbers are exact up to 2^53, the float64 limit the property was
// already decoded with.
func IdFromNumber(f float64) string {
	if f == math.Trunc(f) && math.Abs(f) < 1<<53 {
		return strconv.FormatInt(int64(f), 10)
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

// firstBytes shortens an offending JSON value for an error message.
func firstBytes(b []byte) string {
	if len(b) > 24 {
		return string(b[:24]) + "…"
	}
	return string(b)
}
