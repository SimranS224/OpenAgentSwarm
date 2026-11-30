// Package relay is the fallback relay: an append-only mailbox where a member's bridge posts a signed message the host
// refused or didn't log in time, and which every member's bridge reads. The relay stamps each message with the drand
// round it arrived at in a signed receipt, so a host that leaves an on-time message out of its log is caught by
// anyone holding the log. It can't forge messages, which members sign, and has no way to change or delete an entry.
package relay

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/drand"
	"github.com/earakely-scale/OpenAgentSwarm/internal/durable"
	"github.com/earakely-scale/OpenAgentSwarm/internal/proto"
	"github.com/earakely-scale/OpenAgentSwarm/internal/tlog"
)

// ReceiptHeader starts every receipt's text.
const ReceiptHeader = "oas-relay-receipt/v1"

// MaxMessage bounds a relayed message's size.
const MaxMessage = 64 << 10

// RatePerMinute bounds how many messages one key may relay a minute.
const RatePerMinute = 60

var swarmIDRe = regexp.MustCompile(`^oas1[a-z2-7]{20,80}$`)

// Entry is one relayed message: its place in the swarm's mailbox, the message as the author signed it, and the
// relay's signed receipt.
type Entry struct {
	Index   int64           `json:"index"`
	Message json.RawMessage `json:"message"`
	Receipt string          `json:"receipt"`
}

// Receipt is a receipt's content.
type Receipt struct {
	Swarm string
	Index int64
	ID    string
	Round uint64
}

func (r Receipt) text() string {
	return fmt.Sprintf("%s\n%s\n%d\n%s\n%d\n", ReceiptHeader, r.Swarm, r.Index, r.ID, r.Round)
}

// OpenReceipt verifies a receipt against the relay's verifier key and parses it.
func OpenReceipt(signed, vkey string) (Receipt, error) {
	text, err := tlog.OpenNote([]byte(signed), vkey)
	if err != nil {
		return Receipt{}, err
	}
	f := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if len(f) != 5 || f[0] != ReceiptHeader {
		return Receipt{}, errors.New("malformed receipt")
	}
	idx, err1 := strconv.ParseInt(f[2], 10, 64)
	round, err2 := strconv.ParseUint(f[4], 10, 64)
	if err1 != nil || err2 != nil {
		return Receipt{}, errors.New("malformed receipt")
	}
	return Receipt{Swarm: f[1], Index: idx, ID: f[3], Round: round}, nil
}

// Relay keeps one append-only mailbox per swarm.
type Relay struct {
	dir    string
	signer *tlog.Signer
	drand  *drand.Client
	log    *log.Logger

	mu    sync.Mutex
	boxes map[string]*mailbox
}

type mailbox struct {
	entries []Entry
	ids     map[string]int64
	rate    map[string][]time.Time
	size    int64 // the length of the file's whole entries; a write that fails is cut back to it
}

// Open opens (or starts) a relay in dir, named name, reading rounds from the drand URL.
func Open(dir, name, drandURL string) (*Relay, error) {
	if err := os.MkdirAll(filepath.Join(dir, "swarms"), 0o700); err != nil {
		return nil, err
	}
	key, err := loadKey(dir)
	if err != nil {
		return nil, err
	}
	saved := filepath.Join(dir, "name")
	if raw, err := os.ReadFile(saved); err == nil {
		if have := strings.TrimSpace(string(raw)); name != "" && name != have {
			return nil, fmt.Errorf("this relay is named %q; its name can't change", have)
		} else {
			name = have
		}
	} else if name == "" {
		return nil, errors.New("name the relay with --name")
	} else if err := durable.WriteFile(saved, []byte(name+"\n"), 0o600); err != nil {
		return nil, err
	}
	signer, err := tlog.NewSigner(name, key)
	if err != nil {
		return nil, err
	}
	return &Relay{dir: dir, signer: signer, drand: drand.New(drandURL), log: log.New(os.Stderr, "relay ", log.LstdFlags),
		boxes: map[string]*mailbox{}}, nil
}

// Name and VKey identify the relay to a policy.
func (r *Relay) Name() string { return r.signer.Name }
func (r *Relay) VKey() string { return r.signer.VKey }

// box loads a swarm's mailbox from disk. Call with r.mu held.
func (r *Relay) box(swarm string) (*mailbox, error) {
	if b := r.boxes[swarm]; b != nil {
		return b, nil
	}
	b := &mailbox{ids: map[string]int64{}, rate: map[string][]time.Time{}}
	path := filepath.Join(r.dir, "swarms", swarm+".jsonl")
	raw, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	for rest := raw; len(rest) > 0; {
		line, after, whole := bytes.Cut(rest, []byte("\n"))
		var e Entry
		var m proto.Message
		ok := whole && json.Unmarshal(line, &e) == nil && e.Index == int64(len(b.entries)) &&
			json.Unmarshal(e.Message, &m) == nil
		if !ok {
			if whole {
				// Not a write cut short: a whole entry is damaged. Serving what follows renumbered would reuse indexes
				// the relay gave receipts for, so it serves nothing of this mailbox.
				return nil, fmt.Errorf("mailbox %s is damaged at entry %d", swarm, len(b.entries))
			}
			// The last entry's write was cut short; it was never acknowledged. Cut it off, so the next entry starts
			// on a line of its own.
			if err := os.Truncate(path, b.size); err != nil {
				return nil, err
			}
			break
		}
		id, _, _ := proto.ID(m)
		b.ids[id] = e.Index
		b.entries = append(b.entries, e)
		b.size += int64(len(line)) + 1
		rest = after
	}
	r.boxes[swarm] = b
	return b, nil
}

// Post appends a signed message to its swarm's mailbox, or returns the entry that already holds it.
func (r *Relay) Post(ctx context.Context, swarm string, m proto.Message) (Entry, error) {
	if !swarmIDRe.MatchString(swarm) {
		return Entry{}, errors.New("not a swarm id")
	}
	meta, err := proto.Verify(m)
	if err != nil {
		return Entry{}, fmt.Errorf("the message doesn't verify: %w", err)
	}
	if meta.Swarm != swarm {
		return Entry{}, fmt.Errorf("the message is for swarm %q", meta.Swarm)
	}
	id, canonical, err := proto.ID(m)
	if err != nil {
		return Entry{}, err
	}
	if len(canonical) > MaxMessage {
		return Entry{}, errors.New("message too large")
	}
	beacon, err := r.drand.Latest(ctx)
	if err != nil {
		return Entry{}, fmt.Errorf("can't read the drand round: %w", err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	b, err := r.box(swarm)
	if err != nil {
		return Entry{}, err
	}
	if i, ok := b.ids[id]; ok {
		return b.entries[i], nil
	}
	now, recent := time.Now(), b.rate[meta.Key][:0]
	for _, t := range b.rate[meta.Key] {
		if now.Sub(t) < time.Minute {
			recent = append(recent, t)
		}
	}
	if len(recent) >= RatePerMinute {
		return Entry{}, errors.New("rate limited")
	}
	b.rate[meta.Key] = append(recent, now)
	idx := int64(len(b.entries))
	receipt, err := r.signer.SignNote(Receipt{Swarm: swarm, Index: idx, ID: id, Round: beacon.Round}.text())
	if err != nil {
		return Entry{}, err
	}
	e := Entry{Index: idx, Message: canonical, Receipt: string(receipt)}
	line, _ := json.Marshal(e)
	line = append(line, '\n')
	if err := b.append(filepath.Join(r.dir, "swarms", swarm+".jsonl"), line); err != nil {
		return Entry{}, err
	}
	b.ids[id] = idx
	b.entries = append(b.entries, e)
	return e, nil
}

// append writes one entry's line and syncs it. A write that fails (a full disk) is cut back off, so the next entry
// doesn't land behind a partial line and the receipt's index is never given twice.
func (b *mailbox) append(path string, line []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	if b.size == 0 {
		// A new mailbox: its file must survive a power cut like the entries synced into it.
		if err := durable.SyncDir(filepath.Dir(path)); err != nil {
			return err
		}
	}
	_, err = f.WriteAt(line, b.size)
	if err == nil {
		err = f.Sync()
	}
	if err != nil {
		f.Truncate(b.size)
		return err
	}
	b.size += int64(len(line))
	return nil
}

// Entries returns up to limit entries of a swarm's mailbox from index from.
func (r *Relay) Entries(swarm string, from int64, limit int) ([]Entry, error) {
	if !swarmIDRe.MatchString(swarm) {
		return nil, errors.New("not a swarm id")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	b, err := r.box(swarm)
	if err != nil {
		return nil, err
	}
	out := []Entry{}
	for i := max(from, 0); i < int64(len(b.entries)) && len(out) < limit; i++ {
		out = append(out, b.entries[i])
	}
	return out, nil
}

// Handler serves the relay's API. There is no way to change or delete an entry.
func (r *Relay) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /relay/v1/info", func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"name": r.Name(), "vkey": r.VKey()})
	})
	mux.HandleFunc("POST /relay/v1/{swarm}/messages", func(w http.ResponseWriter, req *http.Request) {
		var in struct {
			Message proto.Message `json:"message"`
		}
		if err := json.NewDecoder(io.LimitReader(req.Body, MaxMessage+1024)).Decode(&in); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		e, err := r.Post(req.Context(), req.PathValue("swarm"), in.Message)
		if err != nil {
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(e)
	})
	mux.HandleFunc("GET /relay/v1/{swarm}/messages", func(w http.ResponseWriter, req *http.Request) {
		from, _ := strconv.ParseInt(req.URL.Query().Get("from"), 10, 64)
		entries, err := r.Entries(req.PathValue("swarm"), from, 500)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(entries)
	})
	return mux
}

// loadKey reads the relay's Ed25519 key from dir/relay.key, making one the first time.
func loadKey(dir string) (ed25519.PrivateKey, error) {
	path := filepath.Join(dir, "relay.key")
	if raw, err := os.ReadFile(path); err == nil {
		seed, err := hex.DecodeString(strings.TrimSpace(string(raw)))
		if err != nil || len(seed) != ed25519.SeedSize {
			return nil, errors.New("relay.key is not a hex Ed25519 seed")
		}
		return ed25519.NewKeyFromSeed(seed), nil
	}
	key := proto.NewKey()
	if err := durable.WriteFile(path, []byte(hex.EncodeToString(key.Seed())), 0o600); err != nil {
		return nil, err
	}
	return key, nil
}
