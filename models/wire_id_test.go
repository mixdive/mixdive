package models

import (
	"encoding/json"
	"testing"
)

func TestWireIdDecoding(t *testing.T) {
	for _, tc := range []struct {
		json string
		want string
		err  bool
	}{
		{`"u1"`, "u1", false},
		{`"  u1 \t"`, "u1", false},
		{`42`, "42", false},
		{`42.0`, "42", false},
		{`-7`, "-7", false},
		{`1e3`, "1000", false},
		{`12.5`, "12.5", false},
		// Beyond 2^53 an integer literal survives digit for digit.
		{`12345678901234567891`, "12345678901234567891", false},
		{`null`, "", false},
		{`""`, "", false},
		{`true`, "", true},
		{`{"id":"u1"}`, "", true},
		{`["u1"]`, "", true},
	} {
		var v struct {
			Id WireId `json:"id"`
		}
		err := json.Unmarshal([]byte(`{"id":`+tc.json+`}`), &v)
		if (err != nil) != tc.err {
			t.Errorf("%s: err = %v, want error %v", tc.json, err, tc.err)
			continue
		}
		if !tc.err && string(v.Id) != tc.want {
			t.Errorf("%s: got %q, want %q", tc.json, v.Id, tc.want)
		}
	}
}

func TestIdFromNumberAgreesWithWireId(t *testing.T) {
	// A property decoded as float64 and the same literal decoded as a
	// WireId must name the same record.
	for _, lit := range []string{"1001", "1001.0", "-3", "12.5", "0.25", "1e3"} {
		var f float64
		if err := json.Unmarshal([]byte(lit), &f); err != nil {
			t.Fatal(err)
		}
		var w WireId
		if err := json.Unmarshal([]byte(lit), &w); err != nil {
			t.Fatal(err)
		}
		if got := IdFromNumber(f); got != string(w) {
			t.Errorf("%s: IdFromNumber %q, WireId %q", lit, got, w)
		}
	}
}
