package client

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
)

// flexFloat accepts a JSON number, a numeric string ("89.0") or null/"-"/"".
// Ok is false when there is no usable number.
type flexFloat struct {
	V  float64
	Ok bool
}

func (f *flexFloat) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || string(b) == "null" {
		return nil
	}
	if b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		s = strings.TrimSpace(strings.ReplaceAll(s, ",", "."))
		v, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return nil // "-" and friends: no mark
		}
		f.V, f.Ok = v, true
		return nil
	}
	var v float64
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	f.V, f.Ok = v, true
	return nil
}

func (f flexFloat) ptr() *float64 {
	if !f.Ok {
		return nil
	}
	v := f.V
	return &v
}

// hhmm trims "08:00:00" to "08:00".
func hhmm(s string) string {
	if len(s) >= 5 && s[2] == ':' {
		return s[:5]
	}
	return s
}
