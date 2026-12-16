package fed

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/earakely-scale/OpenAgentSwarm/internal/tlog"
)

// Reference is what anyone needs to check that a parent swarm accepted a task on a child's result: a checkpoint of the
// parent, the leaves of the child and of the parent task under its state root, and the child task's leaf under the
// state root the parent's citation names, which the parent's rules took from an anchor they checked.
type Reference struct {
	Parent ParentSide `json:"parent"`
	Child  ChildSide  `json:"child"`
}

// ParentSide is a reference's parent checkpoint and its leaves: children/<child>, then tasks/<task>.
type ParentSide struct {
	Checkpoint string `json:"checkpoint"`
	Leaves     []Leaf `json:"leaves"`
}

// ChildSide is a reference's child task: its swarm, its id, and its leaf with the proof the citation carried.
type ChildSide struct {
	Swarm string `json:"swarm"`
	Task  string `json:"task"`
	Leaf  Leaf   `json:"leaf"`
}

// Found is what VerifyReference found: the parent, its checkpoint's size, the cited task, and the child's status there
// and state root the citation names.
type Found struct {
	Parent      string // the parent's swarm id
	Size        int64  // the parent checkpoint's size
	Task        string // the parent task
	ChildStatus string // the child's status in the parent at that size
	ChildState  string // the child state root the citation names
	ChildSize   int64  // the child checkpoint size that root is of
}

// citedTask is what a reference reads of a task leaf, parent or child: its fields by their exact names, as the state
// machine reads a cited child task and the Python checker reads every leaf, so a key that names a field only up to case
// is no such field.
type citedTask struct {
	ID       string
	Status   string
	Citation *taskCitation
	Origin   *taskOrigin
}

type taskCitation struct {
	Child, Task, State string
	Size               int64
}

type taskOrigin struct{ Swarm, Task string }

// object reads raw as a JSON object whose fields go by their exact names: nil for null.
func object(raw json.RawMessage) (map[string]json.RawMessage, error) {
	var m map[string]json.RawMessage
	err := json.Unmarshal(raw, &m)
	return m, err
}

// fields reads m's fields into v, by exact name; a field m doesn't have leaves its v as it is.
func fields(m map[string]json.RawMessage, v map[string]any) error {
	for k, dst := range v {
		if raw, ok := m[k]; ok {
			if err := json.Unmarshal(raw, dst); err != nil {
				return fmt.Errorf("%s: %w", k, err)
			}
		}
	}
	return nil
}

// readTask reads a task leaf's id, status, citation and origin by their exact names; a citation or origin that is
// absent or null is nil.
func readTask(raw json.RawMessage) (citedTask, error) {
	var t citedTask
	m, err := object(raw)
	if err != nil || m == nil {
		return t, errors.New("not a task")
	}
	if err := fields(m, map[string]any{"id": &t.ID, "status": &t.Status}); err != nil {
		return t, err
	}
	if c, err := object(m["citation"]); m["citation"] != nil && err != nil {
		return t, fmt.Errorf("citation: %w", err)
	} else if c != nil {
		t.Citation = &taskCitation{}
		if err := fields(c, map[string]any{"child": &t.Citation.Child, "task": &t.Citation.Task,
			"state": &t.Citation.State, "size": &t.Citation.Size}); err != nil {
			return t, fmt.Errorf("citation: %w", err)
		}
	}
	if o, err := object(m["origin"]); m["origin"] != nil && err != nil {
		return t, fmt.Errorf("origin: %w", err)
	} else if o != nil {
		t.Origin = &taskOrigin{}
		if err := fields(o, map[string]any{"swarm": &t.Origin.Swarm, "task": &t.Origin.Task}); err != nil {
			return t, fmt.Errorf("origin: %w", err)
		}
	}
	return t, nil
}

// VerifyReference checks a reference against the parent's host key and witness rule, which the checker trusts (a
// membership's config holds them): the parent checkpoint's signatures, both parent leaves against its state root, the
// parent task accepted on a citation of the child task, and the child task, accepted and done for the parent task,
// against the state root the citation names.
func VerifyReference(r Reference, hostKey string, witnesses []string, quorum int) (*Found, error) {
	text, err := noteText([]byte(r.Parent.Checkpoint))
	if err != nil {
		return nil, err
	}
	cp, err := tlog.ParseCheckpointText(text)
	if err != nil {
		return nil, err
	}
	name, parent, _, err := Origin(cp.Origin)
	if err != nil {
		return nil, err
	}
	vkey, err := HostVKey(name, hostKey)
	if err != nil {
		return nil, err
	}
	if cp, err = tlog.ParseCheckpoint([]byte(r.Parent.Checkpoint), vkey); err != nil {
		return nil, fmt.Errorf("parent checkpoint: %w", err)
	}
	if n := tlog.Cosigners([]byte(r.Parent.Checkpoint), witnesses); n < quorum {
		return nil, fmt.Errorf("the parent checkpoint carries %d of the %d witness cosignatures it needs", n, quorum)
	}
	state, err := cp.StateRoot()
	if err != nil || state == "" {
		return nil, errors.New("the parent checkpoint names no state root")
	}
	if len(r.Parent.Leaves) != 2 || r.Parent.Leaves[0].Key != "children/"+r.Child.Swarm ||
		r.Parent.Leaves[1].Value == nil {
		return nil, errors.New("a reference proves the parent's children/<child> and tasks/<task> leaves")
	}
	for _, l := range r.Parent.Leaves {
		if err := l.Verify(state); err != nil {
			return nil, fmt.Errorf("parent %w", err)
		}
	}
	var childStatus string
	child, err := object(r.Parent.Leaves[0].Value)
	if r.Parent.Leaves[0].Value == nil || err != nil || child == nil ||
		fields(child, map[string]any{"status": &childStatus}) != nil {
		return nil, errors.New("the parent holds no such child")
	}
	pt, err := readTask(r.Parent.Leaves[1].Value)
	if err != nil {
		return nil, fmt.Errorf("parent task: %w", err)
	}
	if r.Parent.Leaves[1].Key != "tasks/"+pt.ID || pt.Status != "accepted" || pt.Citation == nil ||
		pt.Citation.Child != r.Child.Swarm || pt.Citation.Task != r.Child.Task {
		return nil, errors.New("the parent task wasn't accepted on a citation of this child task")
	}
	if r.Child.Leaf.Key != "tasks/"+r.Child.Task || r.Child.Leaf.Value == nil {
		return nil, errors.New("the reference doesn't prove the child task's leaf")
	}
	if err := r.Child.Leaf.Verify(pt.Citation.State); err != nil {
		return nil, fmt.Errorf("child %w", err)
	}
	ct, err := readTask(r.Child.Leaf.Value)
	if err != nil {
		return nil, fmt.Errorf("child task: %w", err)
	}
	if ct.Status != "accepted" || ct.Origin == nil || ct.Origin.Swarm != parent || ct.Origin.Task != pt.ID {
		return nil, errors.New("the child task isn't an accepted task done for the parent task")
	}
	return &Found{Parent: parent, Size: cp.Size, Task: pt.ID, ChildStatus: childStatus,
		ChildState: pt.Citation.State, ChildSize: pt.Citation.Size}, nil
}
