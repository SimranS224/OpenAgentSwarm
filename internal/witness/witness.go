// Package witness is a minimal checkpoint witness in the spirit of C2SP tlog-witness: it remembers the latest
// checkpoint it cosigned for each log, cosigns a new one only if a consistency proof shows it extends the old one, and
// so stops a host from showing different members different histories.
package witness

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	sumtlog "golang.org/x/mod/sumdb/tlog"

	"github.com/earakely-scale/OpenAgentSwarm/internal/tlog"
)

// Witness cosigns checkpoints.
type Witness struct {
	dir    string
	signer *tlog.Signer
	mu     sync.Mutex
	logs   map[string]*logState
}

type logState struct {
	HostVKey string       `json:"host_vkey"`
	Size     int64        `json:"size"`
	Root     sumtlog.Hash `json:"root"`
}

// New opens a witness that keeps its state in dir.
func New(dir, name string, key ed25519.PrivateKey) (*Witness, error) {
	s, err := tlog.NewSigner(name, key)
	if err != nil {
		return nil, err
	}
	w := &Witness{dir: dir, signer: s, logs: map[string]*logState{}}
	os.MkdirAll(dir, 0o700)
	if raw, err := os.ReadFile(filepath.Join(dir, "logs.json")); err == nil {
		json.Unmarshal(raw, &w.logs)
	}
	return w, nil
}

// VKey is the witness's note verifier key.
func (w *Witness) VKey() string { return w.signer.VKey }

func (w *Witness) save() {
	raw, _ := json.MarshalIndent(w.logs, "", " ")
	tmp := filepath.Join(w.dir, "logs.json.tmp")
	if os.WriteFile(tmp, raw, 0o600) == nil {
		os.Rename(tmp, filepath.Join(w.dir, "logs.json"))
	}
}

// Request asks the witness to cosign a checkpoint.
type Request struct {
	Origin     string            `json:"origin"`
	HostVKey   string            `json:"host_vkey"`
	Checkpoint string            `json:"checkpoint"`
	OldSize    int64             `json:"old_size"`
	Proof      sumtlog.TreeProof `json:"proof"`
}

// ErrConflict carries the size the witness last cosigned, so the host can prove consistency from it.
type ErrConflict struct{ Size int64 }

func (e ErrConflict) Error() string { return fmt.Sprintf("witness is at size %d", e.Size) }

// Add verifies and cosigns.
func (w *Witness) Add(r Request) ([]byte, error) {
	cp, err := tlog.ParseCheckpoint([]byte(r.Checkpoint), r.HostVKey)
	if err != nil {
		return nil, err
	}
	if cp.Origin != r.Origin {
		return nil, errors.New("origin mismatch")
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	st := w.logs[r.Origin]
	if st == nil {
		// First sight of this log: pin its host key. A deployment configures logs from the host's list instead.
		st = &logState{HostVKey: r.HostVKey}
		w.logs[r.Origin] = st
	}
	if st.HostVKey != r.HostVKey {
		return nil, errors.New("this log is pinned to another host key")
	}
	if r.OldSize != st.Size {
		return nil, ErrConflict{Size: st.Size}
	}
	if cp.Size < st.Size {
		return nil, errors.New("checkpoint is older than the last one cosigned")
	}
	if st.Size > 0 && cp.Size > st.Size {
		if err := sumtlog.CheckTree(r.Proof, cp.Size, cp.Root, st.Size, st.Root); err != nil {
			return nil, fmt.Errorf("inconsistent with the cosigned checkpoint at %d: %w", st.Size, err)
		}
	}
	if cp.Size == st.Size && st.Size > 0 && cp.Root != st.Root {
		return nil, errors.New("SPLIT VIEW: same size, different root")
	}
	st.Size, st.Root = cp.Size, cp.Root
	w.save()
	return w.signer.Cosign([]byte(r.Checkpoint))
}

// Handler serves POST /add-checkpoint.
func (w *Witness) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /add-checkpoint", func(rw http.ResponseWriter, req *http.Request) {
		var r Request
		if err := json.NewDecoder(io.LimitReader(req.Body, 1<<20)).Decode(&r); err != nil {
			http.Error(rw, err.Error(), http.StatusBadRequest)
			return
		}
		out, err := w.Add(r)
		var conflict ErrConflict
		if errors.As(err, &conflict) {
			rw.Header().Set("Content-Type", "text/x.tlog.size")
			rw.WriteHeader(http.StatusConflict)
			fmt.Fprintf(rw, "%d\n", conflict.Size)
			return
		}
		if err != nil {
			http.Error(rw, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		rw.Write(out)
	})
	mux.HandleFunc("GET /info", func(rw http.ResponseWriter, req *http.Request) {
		json.NewEncoder(rw).Encode(map[string]string{"vkey": w.VKey()})
	})
	_ = strings.TrimSpace
	return mux
}
