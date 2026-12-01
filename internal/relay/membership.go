package relay

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/mod/sumdb/note"
	sumtlog "golang.org/x/mod/sumdb/tlog"

	"github.com/earakely-scale/OpenAgentSwarm/internal/durable"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/smt"
	"github.com/earakely-scale/OpenAgentSwarm/internal/tlog"
)

// DefaultMaxProofLag is how far, in rounds, the tick a membership proof is against may trail the newest tick the
// relay verified for the swarm: 10 minutes. A member removed, or a key rotated away, at a tick the relay has verified is
// admitted at most this long after on an older proof.
const DefaultMaxProofLag = 200

// MaxProof is the room a post's body has for a membership proof: a checkpoint, one tick, an inclusion proof and two
// map proofs.
const MaxProof = 256 << 10

var (
	// ErrNeedGenesis refuses a post for a swarm the relay holds no genesis for, when the post carries none (HTTP 428).
	ErrNeedGenesis = errors.New("the relay doesn't know this swarm yet: send its genesis")
	// ErrNeedProof refuses a post to a swarm whose members prove membership when the post carries no proof, or one that
	// doesn't verify or is older than the relay takes (HTTP 401). A fresh proof may pass.
	ErrNeedProof = errors.New("needs a membership proof")
	// ErrForbidden refuses a post whose proof verifies but shows the author isn't a current member under the key it
	// signed with, or that the swarm doesn't name this relay (HTTP 403).
	ErrForbidden = errors.New("not admitted")
)

// Submission is a post: the signed message, the swarm's genesis when the relay may not hold it yet, and for a rules-4
// swarm the proof that the author is a current member.
type Submission struct {
	Message proto.Message  `json:"message"`
	Genesis *proto.Message `json:"genesis,omitempty"`
	Proof   *Proof         `json:"proof,omitempty"`
}

// Proof shows, from the swarm's log alone, that a message's author is a current member under the key it signed with,
// and that the swarm's policy names this relay: a final checkpoint (signed by the genesis's host key and cosigned by
// the swarm's witnesses), a clock.tick inside it with its inclusion proof, and the tick's map root's proofs of the
// author's members/<id> leaf and the policy leaf. The checkpoint's signatures vouch for everything in the log, so the
// relay checks no drand signature.
type Proof struct {
	Checkpoint string    `json:"checkpoint"`
	Tick       TickProof `json:"tick"`
	Member     Leaf      `json:"member"`
	Policy     Leaf      `json:"policy"`
}

// TickProof is a clock.tick entry: its log index, its message as logged, and its RFC 6962 inclusion proof in the
// checkpoint's tree.
type TickProof struct {
	Index     int64           `json:"index"`
	Message   json.RawMessage `json:"message"`
	Inclusion []sumtlog.Hash  `json:"inclusion"`
}

// Leaf is one leaf of a tick's state map with its proof against the tick's root (docs/protocol.md, The state map).
type Leaf struct {
	Key   string          `json:"key"`
	Found bool            `json:"found"`
	Value json.RawMessage `json:"value,omitempty"`
	Proof smt.Proof       `json:"proof"`
}

// Anchor is a verified tick: the checkpoint size that covered it, its log index and its round.
type Anchor struct {
	Size  int64  `json:"size"`
	Tick  int64  `json:"tick"`
	Round uint64 `json:"round"`
}

func (a *Anchor) before(b Anchor) bool {
	return a == nil || a.Round < b.Round || (a.Round == b.Round && a.Tick < b.Tick)
}

// trust is what the relay holds about a swarm: from its genesis, the rules, host key and witnesses; whether a map root
// has verified (a relay requiring proofs takes a swarm on older rules from then on), and the log origin of the first
// proof that did, the only one it takes from then on; the newest tick it verified, with the witness rule that tick's
// policy names; and each member key it verified, with the round of the tick that showed it.
type trust struct {
	Genesis   json.RawMessage `json:"genesis"`
	Mapped    bool            `json:"mapped,omitempty"`
	Origin    string          `json:"origin,omitempty"`
	Newest    *Anchor         `json:"newest,omitempty"`
	Witnesses []string        `json:"witnesses,omitempty"`
	Quorum    int             `json:"quorum,omitempty"`

	rules   int
	hostKey string
	members map[string]seenKey
}

type seenKey struct {
	member string
	round  uint64
}

// verdict is what a checked post changes in the swarm's trust once it is kept.
type verdict struct {
	origin    string
	anchor    Anchor
	witnesses []string
	quorum    int
	key       string
	seen      seenKey
}

// genesisWire is the part of a swarm.genesis the relay reads.
type genesisWire struct {
	Kind    string     `json:"oas"`
	Rules   int        `json:"rules"`
	HostKey string     `json:"host_key"`
	Policy  policyWire `json:"policy"`
}

// policyWire is the part of the policy leaf, and of a genesis's policy, the relay reads.
type policyWire struct {
	Relay *struct {
		VKey string `json:"vkey"`
	} `json:"relay"`
	Standbys []struct {
		Key string `json:"key"`
	} `json:"standbys"`
	Witnesses []struct {
		VKey string `json:"vkey"`
	} `json:"witnesses"`
	WitnessQuorum int `json:"witness_quorum"`
}

func (p policyWire) rule() ([]string, int) {
	var vkeys []string
	for _, w := range p.Witnesses {
		vkeys = append(vkeys, w.VKey)
	}
	q := p.WitnessQuorum
	if q == 0 {
		q = len(vkeys)
	}
	return vkeys, q
}

// trustFromGenesis checks a genesis message against the self-certifying swarm id and reads what the relay needs.
func trustFromGenesis(swarm string, g proto.Message) (*trust, error) {
	if _, err := proto.Verify(g); err != nil {
		return nil, fmt.Errorf("the genesis doesn't verify: %w", err)
	}
	id, canonical, err := proto.ID(g)
	if err != nil {
		return nil, err
	}
	if proto.SwarmIDFromGenesis(id) != swarm {
		return nil, errors.New("the genesis is another swarm's")
	}
	t, err := readGenesis(canonical)
	if err != nil {
		return nil, err
	}
	t.Witnesses, t.Quorum = genesisRule(canonical)
	return t, nil
}

// readGenesis reads a genesis's rules and host key; the witnesses come from the trust file or genesisRule.
func readGenesis(canonical []byte) (*trust, error) {
	var m proto.Message
	if err := json.Unmarshal(canonical, &m); err != nil {
		return nil, err
	}
	act, ok := m.Action()
	var g genesisWire
	if !ok || act.Decode(&g) != nil || g.Kind != "swarm.genesis" {
		return nil, errors.New("not a swarm.genesis")
	}
	if _, err := proto.ParseDIDKey(g.HostKey); err != nil {
		return nil, fmt.Errorf("the genesis's host key: %w", err)
	}
	return &trust{Genesis: canonical, rules: g.Rules, hostKey: g.HostKey, members: map[string]seenKey{}}, nil
}

// genesisRule is the witness rule a genesis names: its witnesses' keys and quorum.
func genesisRule(canonical []byte) ([]string, int) {
	var m proto.Message
	json.Unmarshal(canonical, &m)
	act, _ := m.Action()
	var g genesisWire
	act.Decode(&g)
	if g.Rules < 3 {
		return nil, 0 // software before rules 3 ignored a genesis's witnesses
	}
	return g.Policy.rule()
}

// needsProof says whether the swarm's posts need a membership proof: it began on rules 4, or the relay requires proofs
// of every swarm.
func (r *Relay) needsProof(t *trust) bool { return r.RequireProofs || t.rules >= 4 }

// check decides whether a post signed by meta's author and key, of the action kind, is admitted to a swarm the relay
// holds t for, from its cache or the proof, and returns what admitting it teaches the relay. t is a copy the caller
// won't change; cached is the key's entry in its member cache, if any. It runs without the relay's lock.
func (r *Relay) check(t trust, cached *seenKey, swarm string, meta proto.Meta, kind string, p *Proof) (*verdict, error) {
	lag := uint64(orDefault(r.MaxProofLag, DefaultMaxProofLag))
	fresh := func(round uint64) bool { return t.Newest == nil || round+lag >= t.Newest.Round }
	if !r.needsProof(&t) {
		// Posts without proofs, even once the swarm moved onto rules 4 by vote: a proof can't tell that from a log its
		// host made up, alone where the genesis names no witness or under a fresh origin its witnesses cosign, and
		// switched to proofs the relay would refuse members who have none to give.
		return nil, nil
	}
	if t.rules < 4 && !t.Mapped && p == nil {
		return nil, fmt.Errorf("%w: this relay takes posts only from members who prove membership against a "+
			"rules-4 state map, and this swarm began on rules %d", ErrForbidden, max(t.rules, 1))
	}
	if cached != nil && cached.member == meta.Author && fresh(cached.round) && (p == nil || !p.claimsPast(t.Newest)) {
		return nil, nil
	}
	if p == nil {
		return nil, fmt.Errorf("%w: this swarm's members prove membership, and the relay holds no recent proof "+
			"for %s's key", ErrNeedProof, meta.Author)
	}
	v, err := r.verifyProof(t, swarm, meta, kind, p)
	if err != nil {
		return nil, err
	}
	if !fresh(v.anchor.Round) {
		return nil, fmt.Errorf("%w: the proof is against a tick at round %d, and the relay has verified the swarm "+
			"up to round %d; send one against a tick at round %d or later", ErrNeedProof, v.anchor.Round,
			t.Newest.Round, t.Newest.Round-lag)
	}
	return v, nil
}

// claimsPast says whether the proof's tick claims a round past a, unchecked: only then is a proof worth verifying
// for a key the relay already holds.
func (p *Proof) claimsPast(a *Anchor) bool {
	var m proto.Message
	if json.Unmarshal(p.Tick.Message, &m) != nil {
		return false
	}
	var tick struct {
		Round uint64 `json:"round"`
	}
	act, ok := m.Action()
	if !ok || act.Decode(&tick) != nil {
		return false
	}
	return a.before(Anchor{Tick: p.Tick.Index, Round: tick.Round})
}

// standbyPost marks a key the relay admitted as a standby the policy names, in its cache of member keys, so the cache
// never admits that key's later posts as a member's.
const standbyPost = "standby "

// verifyProof checks a membership proof for a post by meta's author and key, and returns what it shows. Its cost is
// bounded: one host signature and one per witness, the tick's signature, an inclusion proof of at most 63 hashes and
// two map proofs of at most 256 each. A host.move, the standby a passed move names announcing it, is admitted from a
// key the policy leaf names as a standby instead of a member's: the same checkpoint, tick and policy leaf prove it.
func (r *Relay) verifyProof(t trust, swarm string, meta proto.Meta, kind string, p *Proof) (*verdict, error) {
	bad := func(format string, a ...any) error {
		return fmt.Errorf("%w: the proof %s", ErrNeedProof, fmt.Sprintf(format, a...))
	}
	cp, err := r.checkCheckpoint(t, swarm, []byte(p.Checkpoint))
	if err != nil {
		return nil, bad("%v", err)
	}
	if p.Tick.Index < 0 || p.Tick.Index >= cp.Size {
		return nil, bad("names tick %d, outside the checkpoint's %d entries", p.Tick.Index, cp.Size)
	}
	if len(p.Tick.Inclusion) > 63 {
		return nil, bad("has an inclusion proof longer than a tree's")
	}
	var tm proto.Message
	if err := json.Unmarshal(p.Tick.Message, &tm); err != nil {
		return nil, bad("tick isn't a message: %v", err)
	}
	_, canonical, err := proto.ID(tm)
	if err != nil {
		return nil, bad("tick: %v", err)
	}
	if err := tlog.CheckInclusion(p.Tick.Inclusion, cp.Size, cp.Root, p.Tick.Index, tlog.LeafFor(canonical)); err != nil {
		return nil, bad("tick isn't entry %d of the checkpoint's tree", p.Tick.Index)
	}
	tmeta, err := proto.Verify(tm)
	if err != nil || tmeta.Key != t.hostKey || tmeta.Swarm != swarm {
		return nil, bad("tick isn't signed by the swarm's host key for this swarm")
	}
	var tick struct {
		Round uint64 `json:"round"`
		Root  string `json:"root"`
	}
	act, ok := tm.Action()
	if !ok || act.Kind != "clock.tick" || act.Decode(&tick) != nil {
		return nil, bad("names entry %d, which isn't a clock.tick", p.Tick.Index)
	}
	root, err := smt.ParseRoot(tick.Root)
	if err != nil {
		return nil, bad("tick carries no state map root (%s), which only rules 4 has", tick.Root)
	}
	var pol policyWire
	if err := verifyLeaf(root, "policy", p.Policy, &pol); err != nil {
		return nil, bad("%v", err)
	}
	if pol.Relay == nil || pol.Relay.VKey != r.VKey() {
		return nil, fmt.Errorf("%w: the swarm's policy at the tick at round %d doesn't name this relay", ErrForbidden,
			tick.Round)
	}
	ws, q := pol.rule()
	a := Anchor{Size: cp.Size, Tick: p.Tick.Index, Round: tick.Round}
	if kind == "host.move" {
		for _, sb := range pol.Standbys {
			if sb.Key == meta.Key {
				return &verdict{origin: cp.Origin, anchor: a, witnesses: ws, quorum: q, key: meta.Key,
					seen: seenKey{standbyPost + meta.Author, tick.Round}}, nil
			}
		}
		return nil, fmt.Errorf("%w: a host.move comes from a standby, and the swarm's policy at the tick at round %d "+
			"names none with key %s", ErrForbidden, tick.Round, meta.Key)
	}
	var mem struct {
		ID      string `json:"id"`
		Key     string `json:"key"`
		Left    bool   `json:"left"`
		Removed bool   `json:"removed"`
	}
	if err := verifyLeaf(root, "members/"+meta.Author, p.Member, &mem); err != nil {
		if errors.Is(err, errAbsent) {
			return nil, fmt.Errorf("%w: %s isn't a member of the swarm at the tick at round %d", ErrForbidden,
				meta.Author, tick.Round)
		}
		return nil, bad("%v", err)
	}
	switch {
	case mem.ID != meta.Author:
		return nil, bad("member leaf is %q's", mem.ID)
	case mem.Removed:
		return nil, fmt.Errorf("%w: %s was removed from the swarm by the tick at round %d", ErrForbidden, meta.Author,
			tick.Round)
	case mem.Left:
		return nil, fmt.Errorf("%w: %s left the swarm by the tick at round %d", ErrForbidden, meta.Author, tick.Round)
	case mem.Key != meta.Key:
		return nil, fmt.Errorf("%w: the message is signed with %s, and %s's key at the tick at round %d is %s",
			ErrForbidden, meta.Key, meta.Author, tick.Round, mem.Key)
	}
	return &verdict{origin: cp.Origin, anchor: a, witnesses: ws, quorum: q, key: meta.Key,
		seen: seenKey{meta.Author, tick.Round}}, nil
}

// checkCheckpoint verifies a checkpoint of the swarm's log: its origin names the swarm, the genesis's host key signed
// it (as the note key named for the origin's host), and the witnesses the relay holds for the swarm cosigned it.
func (r *Relay) checkCheckpoint(t trust, swarm string, raw []byte) (*tlog.Checkpoint, error) {
	if len(raw) > 16<<10 {
		return nil, errors.New("checkpoint is over 16 KiB")
	}
	text, _, ok := strings.Cut(string(raw), "\n")
	name, rest, found := strings.Cut(text, "/s/")
	if !ok || !found || !strings.HasPrefix(rest, swarm+"/") {
		return nil, errors.New("checkpoint's origin doesn't name this swarm")
	}
	pub, _ := proto.ParseDIDKey(t.hostKey)
	vkey, err := note.NewEd25519VerifierKey(name, pub)
	if err != nil {
		return nil, fmt.Errorf("checkpoint's origin: %w", err)
	}
	cp, err := tlog.ParseCheckpoint(raw, vkey, t.Witnesses...)
	if err != nil {
		return nil, fmt.Errorf("checkpoint doesn't verify under the genesis's host key: %w", err)
	}
	// A witness cosigns the first checkpoint of any log the host lists, under any note name for its key, so the host
	// could have a log it makes up witnessed under another origin.
	if t.Origin != "" && cp.Origin != t.Origin {
		return nil, fmt.Errorf("checkpoint is of the log %s, and the relay follows the swarm's log %s", cp.Origin,
			t.Origin)
	}
	if n := tlog.Cosigners(raw, t.Witnesses); n < t.Quorum {
		return nil, fmt.Errorf("checkpoint has %d of the %d witness cosignatures the swarm's policy needs", n, t.Quorum)
	}
	return cp, nil
}

var errAbsent = errors.New("the map holds no such leaf")

// verifyLeaf checks a leaf's proof against root and decodes its value into v; errAbsent when the proof shows the key
// holds nothing.
func verifyLeaf(root smt.Hash, key string, l Leaf, v any) error {
	if l.Key != key {
		return fmt.Errorf("proves leaf %q, not %q", l.Key, key)
	}
	var value []byte
	if l.Found {
		var err error
		if value, err = proto.Canonical(l.Value); err != nil {
			return fmt.Errorf("leaf %s: %v", key, err)
		}
	}
	if err := smt.Verify(root, key, l.Found, value, l.Proof); err != nil {
		return fmt.Errorf("leaf %s doesn't verify against the tick's root", key)
	}
	if !l.Found {
		return errAbsent
	}
	return json.Unmarshal(value, v)
}

// keep records a kept post's verdict in the swarm's trust, and says whether what is saved on disk changed.
func (t *trust) keep(v *verdict) bool {
	if v == nil || (t.Origin != "" && v.origin != t.Origin) {
		return false
	}
	changed := !t.Mapped || t.Origin == ""
	t.Mapped, t.Origin = true, v.origin
	if t.Newest.before(v.anchor) {
		a := v.anchor
		t.Newest, t.Witnesses, t.Quorum = &a, v.witnesses, v.quorum
		changed = true
	}
	if have, ok := t.members[v.key]; !ok || have.round < v.seen.round {
		t.members[v.key] = v.seen
	}
	return changed
}

func (r *Relay) trustPath(swarm string) string {
	return filepath.Join(r.dir, "swarms", swarm+".trust.json")
}

// trustLocked returns the trust the relay holds for a swarm, read from disk the first time, or nil. Call with r.mu
// held.
func (r *Relay) trustLocked(swarm string) (*trust, error) {
	if t := r.trusts[swarm]; t != nil {
		return t, nil
	}
	raw, err := os.ReadFile(r.trustPath(swarm))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var saved trust
	if err := json.Unmarshal(raw, &saved); err != nil {
		return nil, fmt.Errorf("%s: %w", r.trustPath(swarm), err)
	}
	t, err := readGenesis(saved.Genesis)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", r.trustPath(swarm), err)
	}
	t.Mapped, t.Origin, t.Newest, t.Witnesses, t.Quorum = saved.Mapped, saved.Origin, saved.Newest, saved.Witnesses,
		saved.Quorum
	r.trusts[swarm] = t
	return t, nil
}

func (r *Relay) saveTrustLocked(swarm string, t *trust) error {
	raw, err := json.Marshal(t)
	if err != nil {
		return err
	}
	return durable.WriteFile(r.trustPath(swarm), raw, 0o600)
}
