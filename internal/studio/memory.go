package studio

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/danfeideliaoji/Lore/internal/project"
	"github.com/danfeideliaoji/Lore/internal/sillytavern"
	"github.com/danfeideliaoji/Lore/internal/storymemory"
	"github.com/danfeideliaoji/Lore/internal/worldbook"
)

var (
	ErrBusy                 = errors.New("当前已有故事生成，请稍后重试同一行动")
	ErrInvalidActionRequest = errors.New("行动参数无效：需提供有界的 action、request_id 和 story_id")
)

type ActionRequest struct {
	Action         string `json:"action"`
	RequestID      string `json:"request_id,omitempty"`
	StoryID        string `json:"story_id,omitempty"`
	ExpectedTurnID *int   `json:"expected_turn_id,omitempty"`
	RoleplayAs     string `json:"roleplay_as,omitempty"`
	TargetChars    *int   `json:"target_chars,omitempty"`
}

type MemoryStatus struct {
	RecoveryRequired bool                `json:"recovery_required"`
	Persistent       bool                `json:"persistent"`
	StoryID          string              `json:"story_id"`
	TurnID           int                 `json:"turn_id"`
	Busy             bool                `json:"busy"`
	State            storymemory.State   `json:"state"`
	Summary          storymemory.Summary `json:"summary"`
	Plan             string              `json:"plan,omitempty"`
}

type SessionState struct {
	Branches       []storymemory.Branch `json:"branches,omitempty"`
	BranchRevision string               `json:"branch_revision,omitempty"`
	HasCard        bool                 `json:"has_card"`
	Card           *CardSummary         `json:"card"`
	History        []Turn               `json:"history"`
	IsConfigured   bool                 `json:"is_configured"`
	LLM            LLMConfig            `json:"llm"`
	Memory         MemoryStatus         `json:"memory"`
	Project        *project.Info        `json:"project,omitempty"`
}

func (s *Service) GetSession() SessionState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.sessionStateLocked()
}

func (s *Service) sessionStateLocked() SessionState {
	has, card, turns, configured, cfg := s.getSessionStateLocked()
	state := SessionState{HasCard: has, Card: card, History: turns, IsConfigured: configured, LLM: cfg, Memory: s.memoryLocked()}
	if s.projects != nil {
		if has && s.journal != nil {
			revision, branches := s.journal.Branches()
			state.Branches = branches
			state.BranchRevision = strconv.FormatUint(revision, 10)
		}
		state.Project = &project.Info{ID: s.projectID, Title: s.projectDoc.Title}
	}
	return state
}

// Persist the path relative to the project. The active library supplies
// its runtime location, even if a historical event still names the old PC.
const localBooks = "worldbooks"

func NewPersistentService(cfg LLMConfig, client *LLMClient, root string) (*Service, error) {
	return NewPersistentServiceWithWorldBooks(cfg, client, root, "")
}

func NewPersistentServiceWithWorldBooks(cfg LLMConfig, client *LLMClient, root, bookRoot string) (*Service, error) {
	if bookRoot == "" {
		absolute, err := filepath.Abs(root)
		if err != nil {
			return nil, err
		}
		bookRoot = filepath.Join(filepath.Dir(absolute), localBooks)
	}
	library, err := worldbook.NewStore(bookRoot)
	if err != nil {
		return nil, err
	}
	journal, err := storymemory.Open(root)
	if err != nil {
		return nil, err
	}
	if err = journal.ClearKnowledge(context.Background(), journal.Snapshot().Revision); err != nil {
		journal.Close()
		return nil, err
	}
	s := NewService(cfg, client)
	s.journal = journal
	s.worldBookLibrary = library
	snap := journal.Snapshot()
	if snap.Session != nil {
		session := snap.Session
		s.hasCard = true
		s.fileName = sillytavern.SourceName(session.FileName)
		s.parseRes = session.Card
		s.openingID = session.OpeningID
		s.unsuppKeys = session.UnsupportedScripts
		s.turns = snap.Turns
		s.turnSeq = len(snap.Turns)
		s.sessionRevision = 1
		if session.WorldBookID != "" {
			s.worldBookStore = library
			s.worldBookID = session.WorldBookID
		} else if session.Card.WorldBook != nil {
			imported, err := library.RecoverParsedCard(context.Background(), session.FileName, session.Card)
			if err != nil {
				journal.Close()
				return nil, err
			}
			book, err := library.Load(context.Background(), imported.BookID)
			if err != nil {
				journal.Close()
				return nil, err
			}
			if err = journal.BindWorldBook(context.Background(), snap.Revision, storymemory.Binding{Root: localBooks, BookID: imported.BookID}); err != nil {
				journal.Close()
				return nil, err
			}
			s.worldBookStore = library
			s.worldBookID = imported.BookID
			s.parseRes.WorldBook = &book
		}
	}
	return s, nil
}

func newStoryID() (string, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(id[:]), nil
}

// Called with the service mutex held. Publish the new session only after commit.
func (s *Service) startPersistentLocked(card sillytavern.ParseResult, fileName string, unsupported []string, book *worldbook.Store, bookID, openingID string) error {
	id, err := newStoryID()
	if err != nil {
		return err
	}
	session := storymemory.Session{StoryID: id, FileName: fileName, Card: card, UnsupportedScripts: unsupported, WorldBookID: bookID}
	session.OpeningID = openingID
	if book != nil {
		session.WorldBookRoot = localBooks
	}
	return s.journal.Start(s.journal.Snapshot().Revision, session)
}

func (s *Service) cancelInflightLocked() {
	if s.inflightCancel != nil {
		s.inflightCancel()
	}
}

// Close invalidates and cancels any generation before releasing the journal lock.
func (s *Service) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	s.sessionRevision++
	s.cancelInflightLocked()
	var err error
	if s.journal != nil {
		err = s.journal.Close()
	}
	if s.projects != nil {
		err = errors.Join(err, s.projects.Close())
	}
	return err
}

func (s *Service) Memory() MemoryStatus {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.memoryLocked()
}

func (s *Service) memoryLocked() MemoryStatus {
	status := MemoryStatus{Persistent: s.journal != nil, TurnID: s.turnSeq, Busy: s.busy}
	if s.journal != nil {
		snap := s.journal.Snapshot()
		status.RecoveryRequired = errors.Is(s.journal.CheckWritable(context.Background()), storymemory.ErrCommitUnknown)
		status.State = snap.State
		status.Summary = snap.Summary
		status.Plan = snap.Plan
		if snap.Session != nil {
			status.StoryID = snap.Session.StoryID
		}
	}
	if s.projects != nil {
		status.RecoveryRequired = status.RecoveryRequired || errors.Is(s.projects.CheckWritable(context.Background()), project.ErrUnknown)
		if status.StoryID == "" {
			status.StoryID = "empty:" + s.projectID
		}
	}
	return status
}

func copyTurns(turns []Turn) []Turn {
	result := append([]Turn(nil), turns...)
	for i := range result {
		result[i].Trace = copyTurnTrace(turns[i].Trace)
		if turns[i].Plan != nil {
			plan := *turns[i].Plan
			result[i].Plan = &plan
		}
		if turns[i].Execution != nil {
			execution := *turns[i].Execution
			result[i].Execution = &execution
		}
		if turns[i].Director != nil {
			note := *turns[i].Director
			note.PendingOutcomes = append([]string(nil), note.PendingOutcomes...)
			note.NPCReactions = append([]string(nil), note.NPCReactions...)
			note.Lore = append([]string(nil), note.Lore...)
			note.Threads = append([]string(nil), note.Threads...)
			result[i].Director = &note
		}
		result[i].StateChanges = append([]storymemory.Change(nil), turns[i].StateChanges...)
		result[i].MatchedLore = append([]MatchedLore(nil), turns[i].MatchedLore...)
		for j := range result[i].MatchedLore {
			result[i].MatchedLore[j].MatchedKeys = append([]string(nil), turns[i].MatchedLore[j].MatchedKeys...)
		}
	}
	return result
}

// SendActionRequest resolves confirmed retries before invoking the model. Only
// one generation can be in flight; a session epoch fences resets and shutdown.
func (s *Service) SendActionRequest(ctx context.Context, req ActionRequest) (*Turn, error) {
	return s.sendActionObserved(ctx, req, nil)
}

func (s *Service) sendActionObserved(ctx context.Context, req ActionRequest, observer *turnObserver) (*Turn, error) {
	targetChars := 0
	if req.TargetChars != nil {
		targetChars = *req.TargetChars
		if targetChars < 1 || targetChars > storymemory.MaxNarrativeRunes {
			return nil, fmt.Errorf("%w，生成字数参考需为 1–%d", ErrInvalidActionRequest, storymemory.MaxNarrativeRunes)
		}
	}
	s.mu.RLock()
	persistent := s.journal != nil
	s.mu.RUnlock()
	if !persistent {
		if observer != nil || req.RoleplayAs != "" || req.TargetChars != nil {
			return nil, ErrInvalidActionRequest
		}
		return s.SendAction(ctx, req.Action)
	}
	if req.RoleplayAs != "" {
		req.RoleplayAs = strings.TrimSpace(req.RoleplayAs)
		if req.RoleplayAs == "" || !storymemory.ValidRoleplayCharacter(req.RoleplayAs) {
			return nil, fmt.Errorf("%w，角色名须为 1–512 个字符且保持单行", ErrInvalidActionRequest)
		}
	}
	req.Action = strings.TrimSpace(req.Action)
	if req.Action == "" || !utf8.ValidString(req.Action) || utf8.RuneCountInString(req.Action) > storymemory.MaxActionRunes || strings.TrimSpace(req.RequestID) == "" || len(req.RequestID) > 128 || !utf8.ValidString(req.RequestID) || req.StoryID == "" || len(req.StoryID) > 128 {
		return nil, ErrInvalidActionRequest
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, storymemory.ErrClosed
	}
	if err := s.journal.CheckWritable(ctx); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	if !s.hasCard {
		s.mu.Unlock()
		return nil, ErrNoCardLoaded
	}
	snap := s.journal.Snapshot()
	if req.StoryID != snap.Session.StoryID {
		s.mu.Unlock()
		return nil, ErrSessionChanged
	}
	for _, old := range snap.Turns {
		if old.RequestID == req.RequestID {
			s.mu.Unlock()
			if old.PlayerInput != req.Action || old.RoleplayAs != req.RoleplayAs || old.TargetChars != targetChars {
				return nil, storymemory.ErrConflict
			}
			if err := observer.event("accepted", map[string]any{"replayed": true}); err != nil {
				return nil, err
			}
			return &old, nil
		}
	}
	if req.ExpectedTurnID != nil && *req.ExpectedTurnID != len(snap.Turns) {
		s.mu.Unlock()
		return nil, storymemory.ErrConflict
	}
	if s.busy {
		s.mu.Unlock()
		return nil, ErrBusy
	}
	// Confirmed retries only need the journal. Current authoring metadata is
	// required for new generation, not for returning an already saved result.
	projectContext, err := s.projectContextLocked(ctx)
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	if err := validateTurnConfig(s.llmConfig); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	if !s.llmConfig.IsConfigured() {
		s.mu.Unlock()
		return nil, ErrLLMNotConfigured
	}
	s.busy = true
	if observer != nil {
		ctx = context.WithValue(ctx, observerKey{}, observer)
	}
	callCtx, cancel := context.WithTimeout(ctx, 360*time.Second)
	trace := &traceRecorder{trace: storymemory.TurnTrace{Version: 1, Model: truncateRunes(s.llmConfig.Model, 128), PlanningEnabled: s.llmConfig.planningEnabled()}, used: map[string]int{}}
	callCtx = context.WithValue(callCtx, traceKey{}, trace)
	s.inflightCancel = cancel
	epoch := s.sessionRevision
	cfg := s.llmConfig
	char := s.openingCharacterLocked()
	entries := s.getEntriesLocked()
	books, bookID := s.worldBookStore, s.worldBookID
	s.mu.Unlock()
	defer func() { cancel(); s.mu.Lock(); s.busy = false; s.inflightCancel = nil; s.mu.Unlock() }()

	if err := observer.event("accepted", map[string]any{"replayed": false}); err != nil {
		return nil, err
	}
	if err := observer.phase("preparing", "准备上下文"); err != nil {
		return nil, err
	}
	finishError := func(err error) (*Turn, error) {
		s.mu.RLock()
		defer s.mu.RUnlock()
		if s.sessionRevision != epoch || s.closed {
			return nil, ErrSessionChanged
		}
		return nil, err
	}
	if err := validateTurnConfig(cfg); err != nil {
		return finishError(err)
	}
	if books != nil {
		book, err := books.Load(callCtx, bookID)
		if err != nil {
			return finishError(fmt.Errorf("读取世界书 Markdown: %w", err))
		}
		entries = book.Entries
	}
	constantLore := alwaysOnWorldBookLore(entries)
	start := recentHistoryStart(snap.Turns)
	pendingHistory := ""
	if start > snap.Summary.CoveredTurn {
		if err := observer.phase("summarizing", "整理较早剧情"); err != nil {
			return finishError(err)
		}
		summary, err := s.summarizeHistory(callCtx, cfg, snap, start)
		if err != nil {
			if callCtx.Err() != nil {
				return finishError(callCtx.Err())
			}
			if !errors.Is(err, errCompletionTruncated) && !errors.Is(err, errSummaryOutputTooLong) {
				return finishError(err)
			}
			pendingHistory, err = pendingHistoryContext(snap, start)
			if err != nil {
				return finishError(err)
			}
			recordTraceOutcome(callCtx, "摘要未采用，附完整原文继续")
			if err = observer.phase("preparing", "摘要达到输出上限，携带完整旧回合继续"); err != nil {
				return finishError(err)
			}
		} else {
			s.mu.Lock()
			if s.sessionRevision != epoch || s.closed {
				s.mu.Unlock()
				return nil, ErrSessionChanged
			}
			err = s.journal.SummarizeContext(callCtx, snap.Revision, start, summary)
			if err == nil {
				snap = s.journal.Snapshot()
			}
			s.mu.Unlock()
			if err != nil {
				return finishError(err)
			}
		}
	}
	var loreText strings.Builder
	loreText.WriteString(req.Action)
	if req.RoleplayAs != "" {
		loreText.WriteString(" " + req.RoleplayAs)
	}
	// Open goals, old promises and current facts also drive retrieval when the
	// player simply asks to continue. This state is already bounded by the journal.
	stateText, _ := json.Marshal(snap.State)
	loreText.WriteString(" " + snap.Summary.Text + " " + string(stateText))
	for i := len(snap.Turns) - 1; i >= 0 && i >= len(snap.Turns)-2; i-- {
		loreText.WriteString(" ")
		loreText.WriteString(snap.Turns[i].PlayerInput)
	}
	keywordLore, omitted := MatchWorldBookEntries(loreText.String(), entries, 5, DefaultMaxLoreRunes)
	lore := append(constantLore, keywordLore...)
	trace.trace.LoreQuery, trace.trace.LoreQueryTruncated = trace.take("query", loreText.String(), 32*1024)
	trace.trace.EntriesScanned = len(entries)
	messages, budget := assembleMemoryContext(char, lore, omitted, snap, req.Action)
	if targetChars != 0 {
		instruction := fmt.Sprintf("\n\n【本轮正文长度参考】目标约 %d 字。请以剧情、角色互动和自然表达为准，不必凑字数，目标仅供参考。", targetChars)
		messages[len(messages)-1].Content += instruction
		budget.TotalRunes += utf8.RuneCountInString(instruction)
	}
	if pendingHistory != "" {
		messages[0].Content += pendingHistory
		budget.PendingHistoryRunes = utf8.RuneCountInString(pendingHistory)
		budget.SystemPromptRunes += budget.PendingHistoryRunes
		budget.TotalRunes += budget.PendingHistoryRunes
	}
	agentBook := newAgentLore(entries)
	catalog := agentBook.catalog()
	messages[0].Content += loreInstruction + catalog
	budget.LoreCatalogRunes = utf8.RuneCountInString(catalog)
	budget.SystemPromptRunes += utf8.RuneCountInString(loreInstruction + catalog)
	if projectContext != "" {
		messages[0].Content += projectContext
		size := utf8.RuneCountInString(projectContext)
		budget.SystemPromptRunes += size
		budget.TotalRunes += size
	}
	if req.RoleplayAs != "" {
		instruction := roleplayInstruction(req.RoleplayAs)
		messages[0].Content += instruction
		size := utf8.RuneCountInString(instruction)
		budget.SystemPromptRunes += size
		budget.TotalRunes += size
	}
	// The streamed preview has its own limit. The prompt and journal use all
	// selected entries, including the constant entries.
	const maxLorePreviewNames = 5
	previewCount := min(len(lore), maxLorePreviewNames)
	names := make([]string, 0, previewCount)
	for _, item := range lore[:previewCount] {
		names = append(names, truncateRunes(item.Name, DefaultMaxLoreNameRunes))
	}
	if err := observer.event("context_ready", map[string]any{"entries_scanned": len(entries), "matched": budget.LoreEntriesMatched, "used": budget.LoreEntriesUsed, "omitted": omitted, "names": names}); err != nil {
		return finishError(err)
	}
	narrative, changes, plan, calls, budget, err := s.agentTurn(callCtx, cfg, messages, budget, snap, agentBook)
	execution := &storymemory.TurnExecution{Mode: "agent", ModelCalls: calls}
	if err != nil {
		return finishError(err)
	}
	lore = append(lore, agentBook.reads...)
	turn := Turn{ID: len(snap.Turns) + 1, RequestID: req.RequestID, PlayerInput: req.Action, RoleplayAs: req.RoleplayAs, TargetChars: targetChars, ModelOutput: narrative, StateChanges: changes, MatchedLore: lore, Budget: budget, Plan: plan, Execution: execution, Trace: &trace.trace}
	for i := range turn.StateChanges {
		turn.StateChanges[i].SourceTurn = turn.ID
	}
	if err := observer.phase("saving", "保存中"); err != nil {
		return finishError(err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sessionRevision != epoch || s.closed {
		return nil, ErrSessionChanged
	}
	if err = s.journal.CommitContext(callCtx, snap.Revision, turn); err != nil {
		return nil, err
	}
	s.turns = append(s.turns, turn)
	s.turnSeq = turn.ID
	result := copyTurns([]Turn{turn})[0]
	return &result, nil
}
