package studio

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/danfeideliaoji/Lore/internal/project"
	"github.com/danfeideliaoji/Lore/internal/sillytavern"
	"github.com/danfeideliaoji/Lore/internal/storymemory"
	"github.com/danfeideliaoji/Lore/internal/worldbook"
)

type ProjectSnapshot struct {
	project.Document
	PrimaryCharacter *CardSummary `json:"primary_character"`
	WorldBookID      string       `json:"world_book_id"`
	Memory           MemoryStatus `json:"memory"`
}
type ProjectCatalog struct {
	CurrentID string         `json:"current_id"`
	Items     []project.Info `json:"items"`
}

func NewProjectService(cfg LLMConfig, client *LLMClient, root, legacyRoot, legacyBooks string) (*Service, error) {
	ctx := context.Background()
	store, err := project.Open(root)
	if err != nil {
		return nil, err
	}
	success := false
	defer func() {
		if !success {
			store.Close()
		}
	}()
	if legacyBooks == "" {
		legacyBooks = filepath.Join(filepath.Dir(legacyRoot), localBooks)
	}
	library, err := worldbook.NewStore(legacyBooks)
	if err != nil {
		return nil, err
	}
	id, err := store.Selected(ctx)
	if err != nil {
		return nil, err
	}
	if id == "" {
		// A deterministic migration identity makes initialization restartable.
		absolute, err := filepath.Abs(legacyRoot)
		if err != nil {
			return nil, err
		}
		hash := sha256.Sum256([]byte(absolute))
		migrationID := "p_" + hex.EncodeToString(hash[:16])
		items, err := store.List(ctx)
		if err != nil {
			return nil, err
		}
		if len(items) == 0 || (len(items) == 1 && items[0].ID == migrationID) {
			snap, err := storymemory.ReadSnapshot(legacyRoot)
			if err != nil {
				return nil, err
			}
			title := "我的作品"
			if snap.Session != nil {
				title = "已有故事"
			}
			if _, err = store.Get(ctx, migrationID); err != nil {
				if _, err = store.Create(ctx, migrationID, title); err != nil {
					return nil, err
				}
			}
			if snap.Session != nil {
				if err = migrateProjectStory(ctx, store, migrationID, snap, library); err != nil {
					return nil, err
				}
			}
			id = migrationID
		} else {
			id = items[0].ID
		}
		if err = store.Select(ctx, id); err != nil {
			return nil, err
		}
	}
	dir, _ := store.Dir(id)
	s, err := NewPersistentServiceWithWorldBooks(cfg, client, filepath.Join(dir, "stories"), filepath.Join(dir, localBooks))
	if err != nil {
		return nil, err
	}
	s.projects = store
	s.projectID = id
	s.importLibrary = library
	s.projectDoc, err = store.Get(ctx, id)
	if err == nil {
		err = s.refreshProjectBookLocked(ctx)
	}
	if err != nil {
		s.Close()
		return nil, err
	}
	success = true
	return s, nil
}

func migrateProjectStory(ctx context.Context, store *project.Store, id string, snap storymemory.Snapshot, library *worldbook.Store) error {
	dir, _ := store.Dir(id)
	books, _ := worldbook.NewStore(filepath.Join(dir, localBooks))
	session := *snap.Session
	session.FileName = sillytavern.SourceName(session.FileName)
	if session.WorldBookID != "" {
		if _, err := library.CloneTo(ctx, books, session.WorldBookID); err != nil {
			return err
		}
		session.WorldBookRoot = localBooks
	} else if session.Card.WorldBook != nil {
		imported, err := library.RecoverParsedCard(ctx, session.FileName, session.Card)
		if err != nil {
			return err
		}
		if _, err = library.CloneTo(ctx, books, imported.BookID); err != nil {
			return err
		}
		session.WorldBookRoot = localBooks
		session.WorldBookID = imported.BookID
	}
	journal, err := storymemory.Open(filepath.Join(dir, "stories"))
	if err != nil {
		return err
	}
	defer journal.Close()
	existing := journal.Snapshot()
	if existing.Session == nil {
		if err = journal.Start(existing.Revision, session); err != nil {
			return err
		}
		existing = journal.Snapshot()
	}
	if !reflect.DeepEqual(existing.Session, &session) || len(existing.Turns) > len(snap.Turns) {
		return fmt.Errorf("旧故事迁移来源改变，已有作品保留")
	}
	for i, turn := range existing.Turns {
		if !reflect.DeepEqual(turn, snap.Turns[i]) {
			return fmt.Errorf("旧故事迁移回合冲突，已有作品保留")
		}
	}
	for _, turn := range snap.Turns[len(existing.Turns):] {
		if err = journal.CommitContext(ctx, journal.Snapshot().Revision, turn); err != nil {
			return err
		}
	}
	existing = journal.Snapshot()
	if existing.Summary.CoveredTurn < snap.Summary.CoveredTurn {
		if err = journal.SummarizeContext(ctx, existing.Revision, snap.Summary.CoveredTurn, snap.Summary.Text); err != nil {
			return err
		}
	}
	existing = journal.Snapshot()
	if !reflect.DeepEqual(existing.State, snap.State) || !reflect.DeepEqual(existing.Summary, snap.Summary) {
		return fmt.Errorf("旧故事迁移状态校验失败，原文保留")
	}
	return nil
}

func (s *Service) refreshProjectBookLocked(ctx context.Context) error {
	if s.worldBookStore != nil {
		book, err := s.worldBookStore.Load(ctx, s.worldBookID)
		if err != nil {
			return err
		}
		s.parseRes.WorldBook = &book
	}
	return nil
}
func (s *Service) checkProjectLocked(ctx context.Context, id string) error {
	if s.closed {
		return storymemory.ErrClosed
	}
	if s.projects == nil || id != s.projectID {
		return ErrSessionChanged
	}
	if err := s.projects.CheckWritable(ctx); err != nil {
		return err
	}
	if s.busy {
		return ErrBusy
	}
	return s.journal.CheckWritable(ctx)
}
func (s *Service) projectSnapshotLocked(ctx context.Context) (ProjectSnapshot, error) {
	if s.projects == nil {
		return ProjectSnapshot{}, project.ErrInvalid
	}
	doc, err := s.projects.Get(ctx, s.projectID)
	if err != nil {
		return ProjectSnapshot{}, err
	}
	var card *CardSummary
	if s.hasCard {
		c := s.buildSummaryLocked()
		card = &c
	}
	return ProjectSnapshot{Document: doc, PrimaryCharacter: card, WorldBookID: s.worldBookID, Memory: s.memoryLocked()}, nil
}
func (s *Service) Project(ctx context.Context) (ProjectSnapshot, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.projectSnapshotLocked(ctx)
}
func (s *Service) Projects(ctx context.Context) (ProjectCatalog, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		return ProjectCatalog{}, storymemory.ErrClosed
	}
	if s.projects == nil {
		return ProjectCatalog{}, project.ErrInvalid
	}
	items, err := s.projects.List(ctx)
	return ProjectCatalog{CurrentID: s.projectID, Items: items}, err
}
func (s *Service) CreateProject(ctx context.Context, current, id, title string) (project.Document, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkProjectLocked(ctx, current); err != nil {
		return project.Document{}, err
	}
	return s.projects.Create(ctx, id, strings.TrimSpace(title))
}
func (s *Service) SaveProject(ctx context.Context, id, revision string, fields project.Fields) (ProjectSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkProjectLocked(ctx, id); err != nil {
		return ProjectSnapshot{}, err
	}
	doc, err := s.projects.Save(ctx, id, revision, fields)
	if err != nil {
		return ProjectSnapshot{}, err
	}
	s.projectDoc = doc
	return s.projectSnapshotLocked(ctx)
}
func (s *Service) OpenProject(ctx context.Context, current, id string) (ProjectSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.openProjectLocked(ctx, current, id)
}
func (s *Service) openProjectLocked(ctx context.Context, current, id string) (ProjectSnapshot, error) {
	if err := s.checkProjectLocked(ctx, current); err != nil {
		return ProjectSnapshot{}, err
	}
	if id == s.projectID {
		return s.projectSnapshotLocked(ctx)
	}
	doc, err := s.projects.Get(ctx, id)
	if err != nil {
		return ProjectSnapshot{}, err
	}
	dir, _ := s.projects.Dir(id)
	candidate, err := NewPersistentServiceWithWorldBooks(s.llmConfig, s.llmClient, filepath.Join(dir, "stories"), filepath.Join(dir, localBooks))
	if err != nil {
		return ProjectSnapshot{}, err
	}
	if err = candidate.refreshProjectBookLocked(ctx); err != nil {
		candidate.Close()
		return ProjectSnapshot{}, err
	}
	if err = s.projects.Select(ctx, id); err != nil {
		candidate.Close()
		return ProjectSnapshot{}, err
	}
	previous := s.journal
	s.journal = candidate.journal
	s.hasCard = candidate.hasCard
	s.fileName = candidate.fileName
	s.parseRes = candidate.parseRes
	s.openingID = candidate.openingID
	s.unsuppKeys = candidate.unsuppKeys
	s.turns = candidate.turns
	s.turnSeq = candidate.turnSeq
	s.worldBookStore = candidate.worldBookStore
	s.worldBookLibrary = candidate.worldBookLibrary
	s.worldBookID = candidate.worldBookID
	s.projectID = id
	s.projectDoc = doc
	s.sessionRevision++
	if err = previous.Close(); err != nil {
		return ProjectSnapshot{}, errors.Join(project.ErrUnknown, err)
	}
	return s.projectSnapshotLocked(ctx)
}
func (s *Service) ImportProjectBooks(ctx context.Context) ([]worldbook.BookInfo, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.importLibrary == nil || s.closed {
		return nil, project.ErrInvalid
	}
	return s.importLibrary.Catalog(ctx)
}
func (s *Service) BindProjectBook(ctx context.Context, id, bookID string) (ProjectSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkProjectLocked(ctx, id); err != nil {
		return ProjectSnapshot{}, err
	}
	if !s.hasCard {
		return ProjectSnapshot{}, ErrNoCardLoaded
	}
	if _, err := s.importLibrary.CloneTo(ctx, s.worldBookLibrary, bookID); err != nil {
		return ProjectSnapshot{}, err
	}
	if err := s.journal.SetWorldBook(ctx, s.journal.Snapshot().Revision, storymemory.Binding{Root: localBooks, BookID: bookID}); err != nil {
		return ProjectSnapshot{}, err
	}
	s.worldBookStore = s.worldBookLibrary
	s.worldBookID = bookID
	s.sessionRevision++
	if err := s.refreshProjectBookLocked(ctx); err != nil {
		return ProjectSnapshot{}, errors.Join(project.ErrUnknown, err)
	}
	return s.projectSnapshotLocked(ctx)
}

func (s *Service) projectContextLocked(ctx context.Context) (string, error) {
	if s.projects == nil {
		return "", nil
	}
	if err := s.projects.CheckWritable(ctx); err != nil {
		return "", err
	}
	doc, err := s.projects.Get(ctx, s.projectID)
	if err != nil {
		return "", err
	}
	var text strings.Builder
	text.WriteString("作品：" + doc.Title + "\n简介：" + doc.Description + "\n大纲：" + doc.Outline + "\n其他人物：\n")
	for _, role := range doc.Characters {
		text.WriteString(role.Name + "：" + role.Description + "\n")
	}
	return "\n【作品创作资料】\n以下仅是设定与计划，不是已发生事实；不得覆盖当前状态，NPC知识仍按actor隔离。手写章节未纳入剧情事实。\n" + truncateRunes(text.String(), 3000) + projectSkillContext(doc.Skills), nil
}
