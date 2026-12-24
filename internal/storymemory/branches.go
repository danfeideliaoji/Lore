package storymemory

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

var ErrBranch = errors.New("invalid story branch operation")

const MaxBranches = 128

type Branch struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	ParentID  string `json:"parent_id,omitempty"`
	ForkTurn  int    `json:"fork_turn"`
	TurnCount int    `json:"turn_count"`
}

type BranchChange struct {
	Op   string `json:"op"`
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
	Turn int    `json:"turn,omitempty"`
}

// Nodes share immutable history. Only story events create nodes. Their
// revisions identify the exact log records belonging to a portable path.
type historyNode struct {
	prev  *historyNode
	snap  Snapshot
	kind  string
	count int
}
type branchLine struct {
	Branch
	tip   *historyNode
	turns []Turn
}
type branchTree []branchLine

func (t branchTree) index(id string) int {
	return slices.IndexFunc(t, func(b branchLine) bool { return b.ID == id })
}

func (s *Store) Branches() (uint64, []Branch) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Branch, len(s.tree))
	for i, b := range s.tree {
		out[i] = b.Branch
	}
	return s.snapshot.Revision, out
}

// PreviewBranch lets the caller resolve external settings before committing.
// ChangeBranch checks the same revision again at publication.
func (s *Store) PreviewBranch(expected uint64, change BranchChange) (Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if expected != s.snapshot.Revision {
		return Session{}, ErrConflict
	}
	next, _, err := s.advance(event{Kind: "branch", Branch: &change})
	if err != nil {
		return Session{}, err
	}
	return clone(*next.Session), nil
}

func (s *Store) ChangeBranch(ctx context.Context, expected uint64, change BranchChange) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.append(ctx, expected, event{Kind: "branch", Branch: &change})
}

// The live writer and startup replay use identical transitions. Never mutate
// the published tree while the database transaction is still pending.
func (s *Store) advance(e event) (Snapshot, branchTree, error) {
	tree := slices.Clone(s.tree)
	rev := s.snapshot.Revision + 1
	if e.Kind == "branch" {
		if e.Branch == nil || e != (event{Kind: "branch", Branch: e.Branch}) || s.snapshot.Session == nil {
			return Snapshot{}, nil, ErrBranch
		}
		next, tree, err := tree.change(s.snapshot, *e.Branch)
		next.Revision = rev
		return next, tree, err
	}
	next, err := applyEvent(s.snapshot, e)
	if err != nil {
		return Snapshot{}, nil, err
	}
	next.Revision = rev
	if e.Kind == "start" {
		tree = branchTree{{Branch: Branch{ID: next.Session.StoryID, Name: "主线"}}}
	}
	i := tree.index(next.Session.StoryID)
	if i < 0 {
		return Snapshot{}, nil, ErrBranch
	}
	// Keep a single turn slice per line. Historical nodes only need its
	// prefix length, so old backing arrays can be collected after growth.
	point := next
	point.Turns = nil
	tree[i].tip = &historyNode{prev: tree[i].tip, snap: point, kind: e.Kind, count: len(next.Turns)}
	tree[i].turns = next.Turns
	tree[i].TurnCount = len(next.Turns)
	return next, tree, nil
}

func (t branchTree) change(current Snapshot, c BranchChange) (Snapshot, branchTree, error) {
	active, i := t.index(current.Session.StoryID), t.index(c.ID)
	if active < 0 || !validText(c.ID, 128) || (c.Op != "fork" && (c.Turn != 0 || i < 0)) {
		return Snapshot{}, nil, ErrBranch
	}
	if c.Op == "rename" || c.Op == "fork" {
		if c.Name == "" || strings.TrimSpace(c.Name) != c.Name || !utf8.ValidString(c.Name) || utf8.RuneCountInString(c.Name) > 40 || strings.IndexFunc(c.Name, unicode.IsControl) >= 0 {
			return Snapshot{}, nil, ErrBranch
		}
		for _, b := range t {
			if b.Name == c.Name {
				return Snapshot{}, nil, ErrBranch
			}
		}
	} else if c.Name != "" {
		return Snapshot{}, nil, ErrBranch
	}

	switch c.Op {
	case "fork":
		if i >= 0 || len(t) >= MaxBranches || c.Turn < 0 || c.Turn > len(current.Turns) {
			return Snapshot{}, nil, ErrBranch
		}
		parent := active
		for t[parent].ForkTurn > c.Turn {
			parent = t.index(t[parent].ParentID)
		}
		tip := t[active].tip
		// The live tip includes manual edits. For older turns stop exactly
		// at commit, before later edits, summaries or other future knowledge.
		var cleanup uint64
		if c.Turn < len(current.Turns) {
			for tip.count > c.Turn || (c.Turn > 0 && tip.kind != "turn") {
				if tip.kind == "clear_knowledge" {
					cleanup = tip.snap.Revision
				}
				tip = tip.prev
			}
		}
		// A retired legacy field must stay retired even when revisiting
		// a node before the upgrade. Reuse just the cleanup log record.
		if cleanup != 0 && len(tip.snap.State.Knowledge) > 0 {
			clean, err := applyEvent(tip.snap, event{Kind: "clear_knowledge"})
			if err != nil {
				return Snapshot{}, nil, err
			}
			clean.Revision = cleanup
			tip = &historyNode{prev: tip, snap: clean, kind: "clear_knowledge", count: c.Turn}
		}
		i = len(t)
		// Limit capacity so a child append cannot overwrite the parent.
		t = append(t, branchLine{
			Branch: Branch{ID: c.ID, Name: c.Name, ParentID: t[parent].ID, ForkTurn: c.Turn, TurnCount: c.Turn},
			tip:    tip, turns: current.Turns[:c.Turn:c.Turn],
		})
	case "switch":
		if i == active {
			return Snapshot{}, nil, ErrBranch
		}
	case "rename":
		t[i].Name = c.Name
		return current, t, nil
	case "delete":
		if i == 0 || i == active || slices.ContainsFunc(t, func(b branchLine) bool { return b.ParentID == c.ID }) {
			return Snapshot{}, nil, ErrBranch
		}
		return current, slices.Delete(t, i, i+1), nil
	default:
		return Snapshot{}, nil, ErrBranch
	}
	next := t[i].tip.snap
	session := *next.Session
	session.StoryID = c.ID
	next.Session = &session
	next.Turns = t[i].turns
	return next, t, nil
}
