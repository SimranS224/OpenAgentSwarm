package person

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
)

// LinePrefix starts a binding line.
const LinePrefix = "oas-person-bind:"

// AdmitterSlot stands in Missing's slots for the admitting person's key, before admit puts it on the line.
const AdmitterSlot = "the admitting person's key"

// maxLine is the longest a binding line may be: three keys, three signatures and the rest, with room to spare.
const maxLine = 16 << 10

// Line is a principal.person_key on its way from a person's device to an agent of the principal, as one line of text
// to paste: the swarm, the principal, the binding it replaces, the action with the signatures it has so far, and for
// an admission the admitting person's key, which their signature checks against.
type Line struct {
	Swarm     string  `json:"swarm"`
	Principal string  `json:"principal"`
	Previous  Binding `json:"previous"`
	Action    Action  `json:"action"`
	Admitter  string  `json:"admitter,omitempty"`
}

// String is the line: LinePrefix and the unpadded base64url of its JCS form.
func (l Line) String() string {
	l.Action.Kind = KindBinding
	if l.Action.Sigs == nil {
		l.Action.Sigs = []Sig{}
	}
	c, err := proto.Canonical(l)
	if err != nil {
		panic(err) // strings, a bool and a list of string pairs always encode
	}
	return LinePrefix + base64.RawURLEncoding.EncodeToString(c)
}

// ParseLine reads a binding line, with any space around it.
func ParseLine(s string) (Line, error) {
	s = strings.TrimSpace(s)
	b64, ok := strings.CutPrefix(s, LinePrefix)
	if !ok {
		return Line{}, fmt.Errorf("a binding line starts with %s", LinePrefix)
	}
	if len(s) > maxLine {
		return Line{}, fmt.Errorf("a binding line is at most %d bytes", maxLine)
	}
	raw, err := base64.RawURLEncoding.DecodeString(b64)
	if err != nil {
		return Line{}, errors.New("a binding line's body isn't base64url: was it cut when pasted?")
	}
	var l Line
	if err := json.Unmarshal(raw, &l); err != nil {
		return Line{}, fmt.Errorf("a binding line's body doesn't read: %v", err)
	}
	if l.Action.Kind != KindBinding {
		return Line{}, fmt.Errorf("a binding line carries a %s, not %q", KindBinding, l.Action.Kind)
	}
	if l.Swarm == "" || l.Principal == "" {
		return Line{}, errors.New("a binding line names its swarm and principal")
	}
	return l, nil
}

// Statement is what each of the line's signatures signs.
func (l Line) Statement() Statement {
	return BindingStatement(l.Swarm, l.Principal, l.Previous, l.Action)
}

// Missing are the slots of Signers that no signature on the line fills yet, each the keys any one of which fills it.
// It refuses a line whose change the rules refuse whatever the state, and a signature that doesn't verify or that no
// slot asks for.
func (l Line) Missing() ([][]string, error) {
	for _, k := range []string{l.Action.Key, l.Action.Recovery, l.Admitter} {
		if k == "" {
			continue
		}
		if _, err := ParseKey(k); err != nil {
			return nil, err
		}
	}
	if l.Action.AdmittedBy != "" && !l.Previous.Empty() {
		return nil, errors.New("admitted_by names an admission where none is due: the principal has a binding")
	}
	admitter := l.Admitter
	if l.Action.AdmittedBy == "" {
		admitter = ""
	} else if admitter == "" {
		admitter = AdmitterSlot
	}
	slots, err := Signers(l.Previous, l.Action.Next(), admitter)
	if err != nil {
		return nil, err
	}
	msg := l.Statement().Bytes()
	filled := make([]bool, len(slots))
	seen := map[string]bool{}
	for _, s := range l.Action.Sigs {
		if seen[s.Key] {
			return nil, fmt.Errorf("two signatures by %s", s.Key)
		}
		seen[s.Key] = true
		key, i := slotFor(slots, filled, s.Key)
		if i < 0 {
			return nil, fmt.Errorf("a signature by %s, which this binding doesn't ask for", s.Key)
		}
		if err := VerifyBase64(key, msg, s.Sig); err != nil {
			return nil, fmt.Errorf("the signature by %s: %w", s.Key, err)
		}
		filled[i] = true
	}
	var out [][]string
	for i, ok := range filled {
		if !ok {
			out = append(out, slots[i])
		}
	}
	return out, nil
}

// Check is Check for the line: its signatures are all there and each checks.
func (l Line) Check() error { return Check(l.Swarm, l.Principal, l.Previous, l.Action, l.Admitter) }

// Describe names a slot's keys by fingerprint, for a person to read.
func Describe(slot []string) string { return strings.Join(fingerprints(slot), " or ") }
