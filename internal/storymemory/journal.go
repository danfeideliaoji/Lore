package storymemory

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"sync"
)

type event struct {
	Kind        string           `json:"kind"`
	Session     *Session         `json:"session,omitempty"`
	Turn        *Turn            `json:"turn,omitempty"`
	Summary     *Summary         `json:"summary,omitempty"`
	Binding     *Binding         `json:"binding,omitempty"`
	Character   *CharacterFields `json:"character,omitempty"`
	StateSchema *StateSchema     `json:"state_schema,omitempty"`
	StateEdit   *Change          `json:"state_edit,omitempty"`
	Branch      *BranchChange    `json:"branch,omitempty"`
}

type signedRecord struct {
	Version  int    `json:"version"`
	Sequence uint64 `json:"sequence"`
	Previous string `json:"previous"`
	Event    event  `json:"event"`
}

type record struct {
	signedRecord
	Hash string `json:"hash"`
}

type Store struct {
	mu       sync.Mutex
	db       *sql.DB
	commit   func(*sql.Tx) error
	lock     *os.File
	snapshot Snapshot
	tree     branchTree
	hash     string
	poisoned bool
	closed   bool
}

func decodeStrict(data []byte, value any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(value); err != nil {
		return err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("expected a single JSON object")
	}
	return nil
}

func digest(r signedRecord) string {
	data, _ := json.Marshal(r)
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

func applyEvent(snap Snapshot, e event) (Snapshot, error) {
	next := snap
	if e.Branch != nil {
		return Snapshot{}, ErrBranch
	}
	if e.StateSchema != nil && e.Kind != "state_schema" {
		return Snapshot{}, fmt.Errorf("state schema on unrelated event")
	}
	if e.StateEdit != nil && e.Kind != "state_edit" {
		return Snapshot{}, fmt.Errorf("state edit on unrelated event")
	}
	if e.Character != nil && e.Kind != "character" {
		return Snapshot{}, fmt.Errorf("character fields on unrelated event")
	}
	switch e.Kind {
	case "clear_knowledge":
		if snap.Session == nil || e.Session != nil || e.Turn != nil || e.Summary != nil || e.Binding != nil || e.Character != nil || e.StateSchema != nil || e.StateEdit != nil {
			return Snapshot{}, fmt.Errorf("invalid knowledge cleanup")
		}
		state := clone(snap.State)
		state.Knowledge = nil
		for key := range state.SourceTurns {
			var address []string
			if json.Unmarshal([]byte(key), &address) == nil && len(address) > 0 && address[0] == "knowledge" {
				delete(state.SourceTurns, key)
			}
		}
		next.State = state
	case "state_edit":
		if snap.Session == nil || e.StateEdit == nil || e.Session != nil || e.Turn != nil || e.Summary != nil || e.Binding != nil || e.Character != nil || e.StateSchema != nil || e.StateEdit.SourceTurn != 0 || (e.StateEdit.Kind != "world_field" && e.StateEdit.Kind != "actor_field") {
			return Snapshot{}, fmt.Errorf("invalid manual state edit")
		}
		state, err := ApplyChanges(snap.State, []Change{*e.StateEdit})
		if err != nil {
			return Snapshot{}, err
		}
		address, _ := json.Marshal([]string{e.StateEdit.Kind, e.StateEdit.Actor, e.StateEdit.Key})
		delete(state.SourceTurns, string(address))
		next.State = state
	case "state_schema":
		if snap.Session == nil || e.StateSchema == nil || e.Session != nil || e.Turn != nil || e.Summary != nil || e.Binding != nil || e.Character != nil {
			return Snapshot{}, fmt.Errorf("invalid state schema event")
		}
		if err := e.StateSchema.Validate(); err != nil {
			return Snapshot{}, err
		}
		for key, value := range snap.State.WorldFields {
			if err := e.StateSchema.ValidateValue("world", key, value); err != nil {
				return Snapshot{}, err
			}
		}
		for _, fields := range snap.State.ActorFields {
			for key, value := range fields {
				if err := e.StateSchema.ValidateValue("actor", key, value); err != nil {
					return Snapshot{}, err
				}
			}
		}
		next.State = clone(snap.State)
		schema := clone(*e.StateSchema)
		next.State.Schema = &schema
		encoded, err := json.Marshal(next.State)
		if err != nil || len(encoded) > MaxStateBytes {
			return Snapshot{}, fmt.Errorf("state capacity exceeded")
		}
	case "character":
		if snap.Session == nil || e.Character == nil || e.Session != nil || e.Turn != nil || e.Summary != nil || e.Binding != nil {
			return Snapshot{}, fmt.Errorf("invalid character update")
		}
		if !e.Character.valid() {
			return Snapshot{}, ErrInvalidCharacter
		}
		session := clone(*snap.Session)
		session.Card.Character = e.Character.apply(session.Card.Character)
		next.Session = &session
	case "start":
		if e.Session != nil && e.Session.OpeningID != "" && !validText(e.Session.OpeningID, 80) {
			return Snapshot{}, fmt.Errorf("invalid opening ID")
		}
		if e.Session == nil || e.Turn != nil || e.Summary != nil || e.Binding != nil || !validText(e.Session.StoryID, 128) || !validText(e.Session.Card.Character.Name, 512) {
			return Snapshot{}, fmt.Errorf("invalid start event")
		}
		if (e.Session.WorldBookID == "") != (e.Session.WorldBookRoot == "") {
			return Snapshot{}, fmt.Errorf("incomplete world book binding")
		}
		state, _ := ApplyChanges(State{}, nil)
		next = Snapshot{Revision: snap.Revision, Session: e.Session, State: state}
	case "turn":
		if snap.Session == nil || e.Turn == nil || e.Session != nil || e.Summary != nil || e.Binding != nil {
			return Snapshot{}, fmt.Errorf("invalid turn event")
		}
		turn := e.Turn
		if turn.Plan != nil {
			if !validText(*turn.Plan, MaxPlanBytes) || len(*turn.Plan) > MaxPlanBytes {
				return Snapshot{}, fmt.Errorf("invalid story plan")
			}
			if turn.Execution == nil {
				return Snapshot{}, fmt.Errorf("plan requires agent execution")
			}
		}
		if turn.Execution != nil && (turn.Execution.Mode != "agent" || turn.Execution.ModelCalls < 1 || turn.Execution.ModelCalls > 12 || turn.Director != nil) {
			return Snapshot{}, fmt.Errorf("invalid turn execution")
		}
		if turn.RoleplayAs != "" && (turn.Execution == nil || !ValidRoleplayCharacter(turn.RoleplayAs)) {
			return Snapshot{}, fmt.Errorf("invalid turn roleplay character")
		}
		if turn.TargetChars < 0 || turn.TargetChars > MaxNarrativeRunes {
			return Snapshot{}, fmt.Errorf("invalid turn target length")
		}
		if err := validateLegacyNote(turn.Director); err != nil {
			return Snapshot{}, err
		}
		if err := validateTrace(turn.Trace, turn.Execution); err != nil {
			return Snapshot{}, err
		}
		if turn.ID != len(snap.Turns)+1 || !validText(turn.RequestID, 128) || !validText(turn.PlayerInput, MaxActionRunes) || !validText(turn.ModelOutput, MaxNarrativeRunes) {
			return Snapshot{}, fmt.Errorf("invalid turn fields")
		}
		for _, old := range snap.Turns {
			if old.RequestID == turn.RequestID {
				return Snapshot{}, ErrConflict
			}
		}
		for _, c := range turn.StateChanges {
			if c.SourceTurn != turn.ID {
				return Snapshot{}, fmt.Errorf("invalid source turn")
			}
		}
		state, err := ApplyChanges(snap.State, turn.StateChanges)
		if err != nil {
			return Snapshot{}, err
		}
		next.State = state
		if turn.Plan != nil {
			next.Plan = *turn.Plan
		}
		next.Turns = append(snap.Turns, *turn)
	case "summary":
		if snap.Session == nil || e.Summary == nil || e.Session != nil || e.Turn != nil || e.Binding != nil || e.Summary.CoveredTurn <= snap.Summary.CoveredTurn || e.Summary.CoveredTurn > len(snap.Turns) || !validText(e.Summary.Text, MaxSummaryRunes) {
			return Snapshot{}, fmt.Errorf("invalid summary checkpoint")
		}
		next.Summary = *e.Summary
	case "binding", "worldbook":
		if snap.Session == nil || (e.Kind == "binding" && snap.Session.WorldBookID != "") || e.Binding == nil || e.Session != nil || e.Turn != nil || e.Summary != nil || !validText(e.Binding.Root, 4096) || len(e.Binding.BookID) != 67 || e.Binding.BookID[:3] != "wb_" {
			return Snapshot{}, fmt.Errorf("invalid world book binding")
		}
		if _, err := hex.DecodeString(e.Binding.BookID[3:]); err != nil {
			return Snapshot{}, fmt.Errorf("invalid world book ID")
		}
		session := clone(*snap.Session)
		session.WorldBookID = e.Binding.BookID
		session.WorldBookRoot = e.Binding.Root
		next.Session = &session
	default:
		return Snapshot{}, fmt.Errorf("unknown event kind")
	}
	return next, nil
}

func (s *Store) Snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return clone(s.snapshot)
}

// ClearKnowledge retires the current knowledge state while preserving turn history.
func (s *Store) ClearKnowledge(ctx context.Context, expected uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.writable(ctx); err != nil {
		return err
	}
	if expected != s.snapshot.Revision {
		return ErrConflict
	}
	if len(s.snapshot.State.Knowledge) == 0 {
		return nil
	}
	return s.append(ctx, expected, event{Kind: "clear_knowledge"})
}

// CheckWritable rejects a writer that needs recovery before an upstream call.
func (s *Store) CheckWritable(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.writable(ctx)
}

func (s *Store) Start(expected uint64, session Session) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := json.Marshal(session); err != nil {
		return err
	}
	session = clone(session)
	return s.append(context.Background(), expected, event{Kind: "start", Session: &session})
}

func (s *Store) Commit(expected uint64, turn Turn) error {
	return s.CommitContext(context.Background(), expected, turn)
}

func (s *Store) CommitContext(ctx context.Context, expected uint64, turn Turn) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.writable(ctx); err != nil {
		return err
	}
	if _, err := json.Marshal(turn); err != nil {
		return err
	}
	turn = clone(turn)
	for i := range turn.StateChanges {
		turn.StateChanges[i].SourceTurn = turn.ID
	}
	for _, old := range s.snapshot.Turns {
		if old.RequestID == turn.RequestID {
			if reflect.DeepEqual(old, turn) {
				return nil
			}
			return ErrConflict
		}
	}
	return s.append(ctx, expected, event{Kind: "turn", Turn: &turn})
}

func (s *Store) Summarize(expected uint64, covered int, text string) error {
	return s.SummarizeContext(context.Background(), expected, covered, text)
}

func (s *Store) SummarizeContext(ctx context.Context, expected uint64, covered int, text string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.append(ctx, expected, event{Kind: "summary", Summary: &Summary{CoveredTurn: covered, Text: text}})
}

// BindWorldBook upgrades an unbound story without replacing its identity,
// history, state or summary. Existing explicit bindings cannot be repointed.
func (s *Store) BindWorldBook(ctx context.Context, expected uint64, binding Binding) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.writable(ctx); err != nil {
		return err
	}
	if s.snapshot.Session != nil && s.snapshot.Session.WorldBookID != "" {
		if s.snapshot.Session.WorldBookID == binding.BookID && s.snapshot.Session.WorldBookRoot == binding.Root {
			return nil
		}
		return ErrConflict
	}
	return s.append(ctx, expected, event{Kind: "binding", Binding: &binding})
}

// SetWorldBook changes setting membership without treating settings as new story events.
func (s *Store) SetWorldBook(ctx context.Context, expected uint64, binding Binding) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.append(ctx, expected, event{Kind: "worldbook", Binding: &binding})
}

func (s *Store) writable(ctx context.Context) error {
	if s.closed {
		return ErrClosed
	}
	if s.poisoned {
		return ErrCommitUnknown
	}
	return ctx.Err()
}

// Publish the validated snapshot only after SQLite confirms the commit.
func (s *Store) append(ctx context.Context, expected uint64, e event) error {
	if err := s.writable(ctx); err != nil {
		return err
	}
	if expected != s.snapshot.Revision {
		return ErrConflict
	}
	next, tree, err := s.advance(e)
	if err != nil {
		return err
	}
	rec := record{signedRecord: signedRecord{Version: 1, Sequence: expected + 1, Previous: s.hash, Event: e}}
	rec.Hash = digest(rec.signedRecord)
	data, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	if len(data) > MaxRecordBytes {
		return ErrFull
	}
	if err = s.insert(ctx, rec, data); err != nil {
		return err
	}
	s.tree = tree
	s.snapshot = next
	s.hash = rec.Hash
	return nil
}

func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	var err error
	if s.db != nil {
		err = s.db.Close()
	}
	if s.lock != nil {
		err = errors.Join(err, unlockFile(s.lock), s.lock.Close())
	}
	return err
}
