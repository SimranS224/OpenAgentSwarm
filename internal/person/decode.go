package person

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode/utf8"
)

// MaxDepth is how deep the JSON of an action or a binding line may nest, the outermost object being 1.
const MaxDepth = 32

// DecodeAction reads a principal.person_key action from its JSON by its fields' exact names, as rules 4 reads an
// action: a key given twice in any object, a key that names a field only up to case, a value of the wrong type and
// text after the object refuse it; a key that names no field is ignored, and null is the field left out. Text that
// isn't UTF-8, nests deeper than MaxDepth or escapes a lone surrogate is refused, as is an admitted_by or a
// signature's key that isn't printable ASCII.
func DecodeAction(raw []byte) (Action, error) {
	if err := readable(raw); err != nil {
		return Action{}, err
	}
	if err := noRepeatedKeys(raw); err != nil {
		return Action{}, err
	}
	return decodeAction(raw)
}

// readable refuses JSON text that two readers could take differently, or that a recursive reader can't take: text
// that isn't UTF-8, nests deeper than MaxDepth, or escapes half of a surrogate pair alone.
func readable(raw []byte) error {
	if !utf8.Valid(raw) {
		return errors.New("not UTF-8")
	}
	depth, in := 0, false
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if in {
			switch c {
			case '"':
				in = false
			case '\\':
				if pair, err := surrogate(raw, i); err != nil {
					return err
				} else if pair {
					i += 6
				}
				i++
			}
			continue
		}
		switch c {
		case '"':
			in = true
		case '[', '{':
			if depth++; depth > MaxDepth {
				return fmt.Errorf("nested deeper than %d", MaxDepth)
			}
		case ']', '}':
			depth--
		}
	}
	return nil
}

// surrogate reads the escape at raw[i:]: whether it is a \uXXXX that begins a surrogate pair, whose second half
// follows, and an error when it is half of one without its other half.
func surrogate(raw []byte, i int) (bool, error) {
	if i+1 >= len(raw) || raw[i+1] != 'u' {
		return false, nil
	}
	u, ok := hex4(raw, i+2)
	switch {
	case !ok || u < 0xd800 || u > 0xdfff:
		return false, nil
	case u >= 0xdc00:
		return false, errors.New("a lone surrogate")
	}
	if i+7 < len(raw) && raw[i+6] == '\\' && raw[i+7] == 'u' {
		if lo, ok := hex4(raw, i+8); ok && lo >= 0xdc00 && lo <= 0xdfff {
			return true, nil
		}
	}
	return false, errors.New("a lone surrogate")
}

func hex4(raw []byte, at int) (rune, bool) {
	if at+4 > len(raw) {
		return 0, false
	}
	var u rune
	for _, c := range raw[at : at+4] {
		switch {
		case c >= '0' && c <= '9':
			u = u<<4 | rune(c-'0')
		case c >= 'a' && c <= 'f':
			u = u<<4 | rune(c-'a'+10)
		case c >= 'A' && c <= 'F':
			u = u<<4 | rune(c-'A'+10)
		default:
			return 0, false
		}
	}
	return u, true
}

// identifier refuses a field that names a principal, a swarm or a key's fingerprint and isn't printable ASCII without
// spaces, so that nothing read from a line or an action can steer the terminal it is shown on. The error names the
// field, never the text.
func identifier(field, v string) error {
	for i := 0; i < len(v); i++ {
		if v[i] < 0x21 || v[i] > 0x7e {
			return fmt.Errorf("%q holds a character that isn't printable ASCII", field)
		}
	}
	return nil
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
	if err := identifier("admitted_by", a.AdmittedBy); err != nil {
		return Action{}, err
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
			if err := identifier("a signature's key", s.Key); err != nil {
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
