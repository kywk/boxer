package contracts

import (
	"bytes"
	"encoding/json"
	"reflect"
	"unicode/utf8"
)

// encoding/json accepts duplicate keys and case-insensitive struct fields.
// Check the original tokens after binding, including objects inside RawMessage.
func strictJSON(data []byte, dest any) bool {
	if !utf8.Valid(data) || json.Unmarshal(data, dest) != nil {
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	return checkValue(dec, reflect.TypeOf(dest).Elem())
}

func checkValue(dec *json.Decoder, t reflect.Type) bool {
	tok, err := dec.Token()
	if err != nil {
		return false
	}
	if t == reflect.TypeOf(json.RawMessage{}) {
		t = nil
	}
	switch tok {
	case json.Delim('{'):
		seen := map[string]bool{}
		for dec.More() {
			key, err := dec.Token()
			name, ok := key.(string)
			if err != nil || !ok || seen[name] {
				return false
			}
			seen[name] = true
			var child reflect.Type
			if t != nil {
				for i := 0; i < t.NumField(); i++ {
					f := t.Field(i)
					if f.Tag.Get("json") == name {
						child = f.Type
						break
					}
				}
				if child == nil {
					return false
				}
			}
			if !checkValue(dec, child) {
				return false
			}
		}
	case json.Delim('['):
		var child reflect.Type
		if t != nil {
			child = t.Elem()
		}
		for dec.More() {
			if !checkValue(dec, child) {
				return false
			}
		}
	default:
		return tok != nil || t == nil
	}
	_, err = dec.Token()
	return err == nil
}
