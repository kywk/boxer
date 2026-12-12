package contracts

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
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
	return checkValue(dec, reflect.TypeOf(dest).Elem(), 0)
}

func checkValue(dec *json.Decoder, t reflect.Type, depth int) bool {
	tok, err := dec.Token()
	if err != nil {
		return false
	}
	if t == reflect.TypeOf(json.RawMessage{}) {
		t = nil
	}
	if _, container := tok.(json.Delim); container && depth >= 64 {
		return false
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
			if t != nil && t.Kind() == reflect.Map {
				child = t.Elem()
			} else if t != nil {
				for i := 0; i < t.NumField(); i++ {
					f := t.Field(i)
					if strings.Split(f.Tag.Get("json"), ",")[0] == name {
						child = f.Type
						break
					}
				}
				if child == nil {
					return false
				}
			}
			if t == reflect.TypeOf(Step{}) && (name == "credentialRef" || name == "nestedFlowId") {
				v, err := dec.Token()
				if err != nil || v == nil || v == "" {
					return false
				}
				continue
			}
			if !checkValue(dec, child, depth+1) {
				return false
			}
		}
	case json.Delim('['):
		var child reflect.Type
		if t != nil {
			child = t.Elem()
		}
		for dec.More() {
			if !checkValue(dec, child, depth+1) {
				return false
			}
		}
	default:
		return tok != nil || t == nil
	}
	_, err = dec.Token()
	return err == nil
}
