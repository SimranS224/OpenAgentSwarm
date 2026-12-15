package person

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
)

// DecodeAction reads a principal.person_key action from its JSON by its fields' exact names, as rules 4 reads an
// action: a key given twice in any object, a key that names a field only up to case, a value of the wrong type and
// text after the object refuse it; a key that names no field is ignored, and null is the field left out. Strings read
// as encoding/json reads them, a lone surrogate as U+FFFD.
func DecodeAction(raw []byte) (Action, error) {
	if err := noRepeatedKeys(raw); err != nil {
		return Action{}, err
	}
	return decodeAction(raw)
}

func decodeAction(raw []byte) (Action, error) {
	m, err := exactObject(raw, "oas", "key", "recovery", "admitted_by", "strike", "sigs")
	if err != nil {
		return Action{}, fmt.Errorf("a %s action: %w", KindBinding, err)
	}
	var a Action
	for _, f := range []struct {
		name string
		to   *string
	}{{"oas", &a.Kind}, {"key", &a.Key}, {"recovery", &a.Recovery}, {"admitted_by", &a.AdmittedBy}} {
		if *f.to, err = stringField(m, f.name); err != nil {
			return Action{}, err
		}
	}
	if a.Kind != KindBinding {
		return Action{}, fmt.Errorf("the action is a %s, not %q", KindBinding, a.Kind)
	}
	if raw, ok := m["strike"]; ok && string(raw) != "null" {
		if json.Unmarshal(raw, &a.Strike) != nil {
			return Action{}, errors.New(`"strike" isn't true or false`)
		}
	}
	if raw, ok := m["sigs"]; ok && string(raw) != "null" {
		var list []json.RawMessage
		if json.Unmarshal(raw, &list) != nil {
			return Action{}, errors.New(`"sigs" isn't a list`)
		}
		for _, e := range list {
			sm, err := exactObject(e, "key", "sig")
			if err != nil {
				return Action{}, fmt.Errorf("a signature in \"sigs\": %w", err)
			}
			var s Sig
			if s.Key, err = stringField(sm, "key"); err != nil {
				return Action{}, err
			}
			if s.Sig, err = stringField(sm, "sig"); err != nil {
				return Action{}, err
			}
			a.Sigs = append(a.Sigs, s)
		}
	}
	return a, nil
}

// exactObject is raw's keys and values, raw being one JSON object; it refuses a key that names one of names only up
// to case.
func exactObject(raw []byte, names ...string) (map[string]json.RawMessage, error) {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil || m == nil {
		return nil, errors.New("not a JSON object")
	}
	for k := range m {
		if slices.Contains(names, k) {
			continue
		}
		for _, n := range names {
			if strings.EqualFold(k, n) {
				return nil, fmt.Errorf("the key %q names the field %q only up to case", k, n)
			}
		}
	}
	return m, nil
}

// stringField is m's field name as a string, "" for one absent or null.
func stringField(m map[string]json.RawMessage, name string) (string, error) {
	raw, ok := m[name]
	if !ok || string(raw) == "null" {
		return "", nil
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return "", fmt.Errorf("%q isn't a string", name)
	}
	return s, nil
}

// noRepeatedKeys refuses JSON text that isn't one value, or in which an object gives a key twice, the keys compared
// as encoding/json decodes them.
func noRepeatedKeys(raw []byte) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var walk func() error
	walk = func() error {
		tok, err := dec.Token()
		if err != nil {
			return errors.New("not JSON")
		}
		switch tok {
		case json.Delim('['):
			for dec.More() {
				if err := walk(); err != nil {
					return err
				}
			}
		case json.Delim('{'):
			seen := map[string]bool{}
			for dec.More() {
				tok, err := dec.Token()
				if err != nil {
					return errors.New("not JSON")
				}
				k := tok.(string)
				if seen[k] {
					return fmt.Errorf("the key %q is given twice", k)
				}
				seen[k] = true
				if err := walk(); err != nil {
					return err
				}
			}
		default:
			return nil
		}
		if _, err := dec.Token(); err != nil {
			return errors.New("not JSON")
		}
		return nil
	}
	if err := walk(); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return errors.New("text after the JSON value")
	}
	return nil
}
