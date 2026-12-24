package studio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/danfeideliaoji/Lore/internal/project"
	"github.com/danfeideliaoji/Lore/internal/sillytavern"
	"github.com/danfeideliaoji/Lore/internal/storymemory"
	"github.com/danfeideliaoji/Lore/internal/worldbook"
)

var (
	ErrNoCardLoaded   = errors.New("尚未加载角色卡，请先选择或上传卡片")
	ErrEmptyAction    = errors.New("行动内容不能为空")
	ErrSessionChanged = errors.New("故事设定或会话已经改变，请重新发送行动")
)

// Service coordinates in-memory interactive story sessions and model invocations.
type Service struct {
	mu          sync.RWMutex
	llmConfig   LLMConfig
	llmClient   *LLMClient
	modelConfig *modelConfigFile

	// In-memory story session state
	hasCard          bool
	fileName         string
	parseRes         sillytavern.ParseResult
	openingID        string
	unsuppKeys       []string
	turns            []Turn
	turnSeq          int
	worldBookStore   *worldbook.Store
	worldBookLibrary *worldbook.Store
	worldBookID      string
	sessionRevision  uint64
	journal          *storymemory.Store
	busy             bool
	closed           bool
	inflightCancel   context.CancelFunc
	projects         *project.Store
	projectID        string
	projectDoc       project.Document
	importLibrary    *worldbook.Store
}

// NewService creates a thread-safe story service.
func NewService(cfg LLMConfig, client *LLMClient) *Service {
	if client == nil {
		client = NewLLMClient()
	}
	return &Service{
		llmConfig: copyLLMConfig(cfg),
		llmClient: client,
	}
}

// UpdateConfig updates the model endpoint and credentials safely.
func (s *Service) UpdateConfig(cfg LLMConfig) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.llmConfig = copyLLMConfig(cfg)
}

// ConfigureModel never exposes an existing key to the browser. Blank input
// preserves it; clearing requires an explicit flag.
func (s *Service) ConfigureModel(apiBase, model, key string, clearKey bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.configureModelLocked(apiBase, model, key, clearKey)
}

func (s *Service) configureModelLocked(apiBase, model, key string, clearKey bool) {
	s.llmConfig = configuredModel(s.llmConfig, apiBase, model, key, clearKey)
}
func configuredModel(cfg LLMConfig, apiBase, model, key string, clearKey bool) LLMConfig {
	if cfg.APIBase != apiBase || cfg.Model != model {
		cfg.ThinkingMode = ""
	}
	cfg.APIBase = apiBase
	cfg.Model = model
	if clearKey {
		cfg.APIKey = ""
	} else if key != "" {
		cfg.APIKey = key
	}
	return cfg
}

// ConfigureModelAndTurn applies validated next-turn settings atomically. An
// in-flight turn keeps the configuration snapshot taken before its first call.
func (s *Service) ConfigureModelAndTurn(apiBase, model, key string, clearKey bool, planning *bool, maxCalls *int) error {
	return s.ConfigureModelAndTurnContext(context.Background(), apiBase, model, key, clearKey, planning, maxCalls)
}
func (s *Service) ConfigureModelAndTurnContext(ctx context.Context, apiBase, model, key string, clearKey bool, planning *bool, maxCalls *int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return storymemory.ErrClosed
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	cfg := copyLLMConfig(s.llmConfig)
	if planning != nil {
		enabled := *planning
		cfg.PlanningEnabled = &enabled
	}
	if maxCalls != nil {
		if *maxCalls < 1 || *maxCalls > MaxTurnCallsLimit {
			return fmt.Errorf("每轮模型调用上限需为1至%d", MaxTurnCallsLimit)
		}
		cfg.MaxTurnCalls = *maxCalls
	}
	if err := validateTurnConfig(cfg); err != nil {
		return err
	}
	cfg = configuredModel(cfg, apiBase, model, key, clearKey)
	if s.modelConfig != nil {
		if err := s.modelConfig.save(ctx, cfg); err != nil {
			return err
		}
	}
	s.llmConfig = cfg
	return nil
}

func safeLLMConfig(cfg LLMConfig) LLMConfig {
	enabled := cfg.planningEnabled()
	return LLMConfig{APIBase: cfg.APIBase, Model: cfg.Model, ThinkingMode: cfg.ThinkingMode,
		PlanningEnabled: &enabled, MaxTurnCalls: cfg.maxTurnCalls()}
}

// GetConfig returns the current LLM configuration (excluding API key).
func (s *Service) GetConfig() LLMConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return safeLLMConfig(s.llmConfig)
}

// LoadCard parses a character card using sillytavern.ParseCharacterCard,
// initializes an in-memory session, and resets dialogue history.
func (s *Service) LoadCard(fileName string, data []byte) (*CardSummary, error) {
	state, err := s.LoadCardSession(context.Background(), fileName, data, nil, "")
	if err != nil {
		return nil, err
	}
	return state.Card, nil
}

// LoadCardSession loads all optional inputs before a single durable start event,
// and returns the session created by that event under the same service lock.
func (s *Service) LoadCardSession(ctx context.Context, fileName string, data []byte, books *worldbook.Store, bookID string) (*SessionState, error) {
	return s.loadCardSession(ctx, fileName, data, books, bookID, nil, nil, nil)
}

func (s *Service) LoadProjectCard(ctx context.Context, fileName string, data []byte, projectID, storyID string, turnID int) (*SessionState, error) {
	return s.loadCardSession(ctx, fileName, data, nil, "", &projectID, &storyID, &turnID)
}

func (s *Service) loadCardSession(ctx context.Context, fileName string, data []byte, books *worldbook.Store, bookID string, expectedProject, expectedStory *string, expectedTurn *int) (*SessionState, error) {
	s.mu.RLock()
	originProject := s.projectID
	originLibrary := s.worldBookLibrary
	originRevision, originTurn := s.sessionRevision, s.turnSeq
	if expectedStory != nil && (s.memoryLocked().StoryID != *expectedStory || s.turnSeq != *expectedTurn) {
		s.mu.RUnlock()
		return nil, ErrSessionChanged
	}
	if s.projects != nil {
		if err := s.checkProjectLocked(ctx, originProject); err != nil {
			s.mu.RUnlock()
			return nil, err
		}
	}
	if s.projects != nil && expectedProject != nil && *expectedProject != originProject {
		s.mu.RUnlock()
		return nil, ErrSessionChanged
	}
	s.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	fileName = sillytavern.SourceName(fileName)
	res, err := sillytavern.ParseCharacterCard(fileName, data)
	if err != nil {
		return nil, fmt.Errorf("解析角色卡失败: %w", err)
	}
	// Publish the file library before the start event references it. An unused
	// published book is reusable if a later story append fails.
	if books == nil && res.WorldBook != nil {
		library := originLibrary
		if library != nil {
			imported, err := library.ImportParsedCard(ctx, fileName, res)
			if err != nil {
				return nil, err
			}
			books = library
			bookID = imported.BookID
		}
	}
	if books != nil {
		if originLibrary != nil && books.Root() != originLibrary.Root() {
			if _, err := books.CloneTo(ctx, originLibrary, bookID); err != nil {
				return nil, err
			}
			books = originLibrary
		}
		book, err := books.Load(ctx, bookID)
		if err != nil {
			return nil, err
		}
		res.WorldBook = &book
	} else if bookID != "" {
		return nil, fmt.Errorf("world book store is nil")
	}

	// Scan unexecuted extension scripts from RawCard
	var unsuppKeys []string
	if len(res.RawCard) > 0 {
		var raw map[string]interface{}
		if err := json.Unmarshal(res.RawCard, &raw); err == nil {
			if d, ok := raw["data"].(map[string]interface{}); ok {
				if ext, ok := d["extensions"].(map[string]interface{}); ok {
					for k := range ext {
						if k == "regex_scripts" || k == "tavern_helper" || k == "depth_prompt" {
							unsuppKeys = append(unsuppKeys, k)
						}
					}
				}
			}
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return nil, storymemory.ErrClosed
	}
	if s.projectID != originProject {
		return nil, ErrSessionChanged
	}
	if s.projects != nil && (s.sessionRevision != originRevision || s.turnSeq != originTurn) {
		return nil, ErrSessionChanged
	}
	if s.projects != nil {
		if err := s.checkProjectLocked(ctx, originProject); err != nil {
			return nil, err
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	openingID := ""
	if presets := cardOpenings(res.Character); len(presets) > 0 {
		openingID = presets[0].ID
	}
	if s.journal != nil {
		if err := s.startPersistentLocked(res, fileName, unsuppKeys, books, bookID, openingID); err != nil {
			return nil, err
		}
	}
	s.cancelInflightLocked()
	s.hasCard = true
	s.fileName = fileName
	s.parseRes = res
	s.openingID = openingID
	s.unsuppKeys = unsuppKeys
	s.turns = nil
	s.turnSeq = 0
	s.worldBookStore = books
	s.worldBookID = bookID
	s.sessionRevision++

	state := s.sessionStateLocked()
	return &state, nil
}

// GetSessionState returns a snapshot of the current loaded card, history, and LLM status.
func (s *Service) GetSessionState() (bool, *CardSummary, []Turn, bool, LLMConfig) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.getSessionStateLocked()
}

func (s *Service) getSessionStateLocked() (bool, *CardSummary, []Turn, bool, LLMConfig) {

	isConfigured := s.llmConfig.IsConfigured()
	safeCfg := safeLLMConfig(s.llmConfig)

	if !s.hasCard {
		return false, nil, nil, isConfigured, safeCfg
	}

	summary := s.buildSummaryLocked()
	turnsCopy := copyTurns(s.turns)

	return true, &summary, turnsCopy, isConfigured, safeCfg
}

// RestartStory resets conversation history while keeping the loaded character card.
func (s *Service) RestartStory() error {
	_, err := s.RestartStorySession()
	return err
}

func (s *Service) RestartStorySession() (*SessionState, error) {
	return s.restartStorySession(nil, nil, nil)
}

func (s *Service) RestartProjectStory(projectID, storyID string) (*SessionState, error) {
	return s.restartStorySession(&projectID, &storyID, nil)
}
func (s *Service) RestartProjectOpening(projectID, storyID, openingID string) (*SessionState, error) {
	return s.restartStorySession(&projectID, &storyID, &openingID)
}
func (s *Service) restartStorySession(expectedProject, expectedStory, selectedOpening *string) (*SessionState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if expectedProject != nil && (s.projectID != *expectedProject || s.memoryLocked().StoryID != *expectedStory) {
		return nil, ErrSessionChanged
	}
	if s.projects != nil {
		if err := s.checkProjectLocked(context.Background(), s.projectID); err != nil {
			return nil, err
		}
	}

	if !s.hasCard {
		return nil, ErrNoCardLoaded
	}
	if s.closed {
		return nil, storymemory.ErrClosed
	}
	openingID := s.openingID
	if openingID == "" {
		openingID = s.selectedOpeningIDLocked()
	}
	if selectedOpening != nil {
		found := false
		for _, preset := range cardOpenings(s.parseRes.Character) {
			if preset.ID == *selectedOpening {
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("开场白不存在，请重新读取角色卡")
		}
		openingID = *selectedOpening
	}
	if s.journal != nil {
		if err := s.startPersistentLocked(s.parseRes, s.fileName, s.unsuppKeys, s.worldBookStore, s.worldBookID, openingID); err != nil {
			return nil, err
		}
	}
	s.cancelInflightLocked()
	s.openingID = openingID
	s.turns = nil
	s.turnSeq = 0
	s.sessionRevision++
	state := s.sessionStateLocked()
	return &state, nil
}

// SendAction matches lore, constructs prompt with bounded context budget,
// calls the configured LLM, and appends the new turn to in-memory history.
func (s *Service) SendAction(ctx context.Context, action string) (*Turn, error) {
	s.mu.RLock()
	persistent := s.journal != nil
	s.mu.RUnlock()
	if persistent {
		id, err := newStoryID()
		if err != nil {
			return nil, err
		}
		return s.SendActionRequest(ctx, ActionRequest{Action: action, RequestID: id, StoryID: s.Memory().StoryID})
	}
	trimmedAction := strings.TrimSpace(action)
	if trimmedAction == "" {
		return nil, ErrEmptyAction
	}

	s.mu.RLock()
	if !s.hasCard {
		s.mu.RUnlock()
		return nil, ErrNoCardLoaded
	}
	char := s.openingCharacterLocked()
	firstMsg := char.FirstMessage
	entries := s.getEntriesLocked()
	history := make([]Turn, len(s.turns))
	copy(history, s.turns)
	cfg := s.llmConfig
	store, bookID, revision := s.worldBookStore, s.worldBookID, s.sessionRevision
	s.mu.RUnlock()
	if store != nil {
		book, err := store.Load(ctx, bookID)
		if err != nil {
			return nil, fmt.Errorf("读取世界书 Markdown 失败: %w", err)
		}
		entries = book.Entries
	}

	constantLore := alwaysOnWorldBookLore(entries)

	// 1. Lore matching based on player action and recent history text
	var contextText strings.Builder
	contextText.WriteString(trimmedAction)
	for i := len(history) - 1; i >= 0 && i >= len(history)-2; i-- {
		contextText.WriteString(" ")
		contextText.WriteString(history[i].PlayerInput)
	}

	keywordLore, loreOmitted := MatchWorldBookEntries(
		contextText.String(),
		entries,
		5, // max entries
		DefaultMaxLoreRunes,
	)
	matchedLore := append(constantLore, keywordLore...)

	// 2. Assemble context messages with strict budgets
	messages, budget := AssembleContext(char, firstMsg, matchedLore, loreOmitted, history, trimmedAction)

	// 3. Call LLM
	modelReply, err := s.llmClient.CallCompletion(ctx, cfg, messages)
	if err != nil {
		return nil, err
	}

	// 4. Record new turn in memory
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sessionRevision != revision {
		return nil, ErrSessionChanged
	}

	s.turnSeq++
	turn := Turn{
		ID:          s.turnSeq,
		PlayerInput: trimmedAction,
		ModelOutput: modelReply,
		MatchedLore: matchedLore,
		Budget:      budget,
	}
	s.turns = append(s.turns, turn)

	return &turn, nil
}

func (s *Service) buildSummaryLocked() CardSummary {
	char := s.openingCharacterLocked()
	descRunes := utf8.RuneCountInString(char.Description)
	descPreview := char.Description
	if descRunes > 200 {
		descPreview = string([]rune(char.Description)[:200]) + "..."
	}

	firstMsg := char.FirstMessage
	firstMsgRunes := utf8.RuneCountInString(firstMsg)
	firstMsgBytes := len(firstMsg)

	wbName := ""
	wbEntriesCount := 0
	if s.parseRes.WorldBook != nil {
		wbName = s.parseRes.WorldBook.Name
		wbEntriesCount = len(s.parseRes.WorldBook.Entries)
	}

	return CardSummary{
		Openings:           cardOpenings(s.parseRes.Character),
		OpeningID:          s.selectedOpeningIDLocked(),
		OpeningNotice:      s.openingNoticeLocked(),
		FileName:           s.fileName,
		Name:               char.Name,
		Spec:               char.Spec,
		SpecVersion:        char.SpecVersion,
		DescriptionPreview: descPreview,
		DescriptionRunes:   descRunes,
		FirstMessage:       firstMsg,
		FirstMessageRunes:  firstMsgRunes,
		FirstMessageBytes:  firstMsgBytes,
		WorldBookName:      wbName,
		WorldBookEntries:   wbEntriesCount,
		Warnings:           append([]sillytavern.Warning(nil), s.parseRes.Warnings...),
		UnsupportedScripts: append([]string(nil), s.unsuppKeys...),
	}
}

func (s *Service) getEntriesLocked() []sillytavern.BookEntry {
	if s.parseRes.WorldBook != nil {
		return s.parseRes.WorldBook.Entries
	}
	return nil
}
