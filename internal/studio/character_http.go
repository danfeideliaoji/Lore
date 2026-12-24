package studio

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"

	"github.com/danfeideliaoji/Lore/internal/project"
	"github.com/danfeideliaoji/Lore/internal/storymemory"
)

type CharacterDocument struct {
	ProjectID      string                      `json:"project_id"`
	StoryID        string                      `json:"story_id"`
	ExpectedTurnID int                         `json:"expected_turn_id"`
	Revision       string                      `json:"revision"`
	Fields         storymemory.CharacterFields `json:"fields"`
}

func (s *Service) characterDocumentLocked() CharacterDocument {
	snap := s.journal.Snapshot()
	return CharacterDocument{s.projectID, snap.Session.StoryID, s.turnSeq, strconv.FormatUint(snap.Revision, 10), storymemory.CharacterFieldsOf(s.parseRes.Character)}
}

func (s *Service) PrimaryCharacter(ctx context.Context, projectID, storyID string) (CharacterDocument, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		return CharacterDocument{}, storymemory.ErrClosed
	}
	if err := ctx.Err(); err != nil {
		return CharacterDocument{}, err
	}
	if s.projects == nil || !s.hasCard {
		return CharacterDocument{}, ErrNoCardLoaded
	}
	if s.projectID != projectID || s.memoryLocked().StoryID != storyID {
		return CharacterDocument{}, ErrSessionChanged
	}
	return s.characterDocumentLocked(), nil
}

func (s *Service) SavePrimaryCharacter(ctx context.Context, doc CharacterDocument) (CharacterDocument, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkProjectLocked(ctx, doc.ProjectID); err != nil {
		return CharacterDocument{}, err
	}
	if !s.hasCard {
		return CharacterDocument{}, ErrNoCardLoaded
	}
	if s.memoryLocked().StoryID != doc.StoryID {
		return CharacterDocument{}, ErrSessionChanged
	}
	revision, err := strconv.ParseUint(doc.Revision, 10, 64)
	if err != nil || revision == 0 {
		return CharacterDocument{}, project.ErrInvalid
	}
	if storymemory.CharacterFieldsOf(s.parseRes.Character) == doc.Fields {
		return s.characterDocumentLocked(), nil
	}
	if s.turnSeq != doc.ExpectedTurnID {
		return CharacterDocument{}, ErrSessionChanged
	}
	if err = s.journal.UpdateCharacter(ctx, revision, doc.Fields); err != nil {
		return CharacterDocument{}, err
	}
	s.parseRes.Character = s.journal.Snapshot().Session.Card.Character
	s.sessionRevision++
	return s.characterDocumentLocked(), nil
}

func (s *Server) handleGetCharacter(w http.ResponseWriter, r *http.Request) {
	doc, err := s.service.PrimaryCharacter(r.Context(), r.URL.Query().Get("project_id"), r.URL.Query().Get("story_id"))
	if err != nil {
		s.writeMutationError(w, err, 400)
		return
	}
	s.writeJSON(w, 200, doc)
}
func (s *Server) handleSaveCharacter(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, storymemory.MaxRecordBytes)
	var req struct {
		ProjectID      string                       `json:"project_id"`
		StoryID        string                       `json:"story_id"`
		ExpectedTurnID *int                         `json:"expected_turn_id"`
		Revision       string                       `json:"revision"`
		Fields         *storymemory.CharacterFields `json:"fields"`
	}
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		s.writeJSONError(w, 400, "主角色资料格式无效："+err.Error())
		return
	}
	if err := decoder.Decode(new(any)); err != io.EOF || req.ExpectedTurnID == nil || *req.ExpectedTurnID < 0 || req.Fields == nil || req.Revision == "" {
		s.writeJSONError(w, 400, "请提交完整角色资料及当前故事版本")
		return
	}
	doc, err := s.service.SavePrimaryCharacter(r.Context(), CharacterDocument{req.ProjectID, req.StoryID, *req.ExpectedTurnID, req.Revision, *req.Fields})
	if err != nil {
		s.writeMutationError(w, err, 400)
		return
	}
	s.writeJSON(w, 200, doc)
}
