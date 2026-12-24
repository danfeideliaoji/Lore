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

type StateValueDocument struct {
	ProjectID      string            `json:"project_id"`
	StoryID        string            `json:"story_id"`
	ExpectedTurnID int               `json:"expected_turn_id"`
	Revision       string            `json:"revision"`
	State          storymemory.State `json:"state"`
}

func (s *Service) stateValueDocumentLocked() StateValueDocument {
	snap := s.journal.Snapshot()
	return StateValueDocument{s.projectID, snap.Session.StoryID, s.turnSeq, strconv.FormatUint(snap.Revision, 10), snap.State}
}

func (s *Service) StateValueDocument(ctx context.Context, projectID, storyID string) (StateValueDocument, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		return StateValueDocument{}, storymemory.ErrClosed
	}
	if err := ctx.Err(); err != nil {
		return StateValueDocument{}, err
	}
	if s.projects == nil || !s.hasCard {
		return StateValueDocument{}, ErrNoCardLoaded
	}
	if s.projectID != projectID || s.memoryLocked().StoryID != storyID {
		return StateValueDocument{}, ErrSessionChanged
	}
	return s.stateValueDocumentLocked(), nil
}

func (s *Service) SaveStateValue(ctx context.Context, doc StateValueDocument, change storymemory.Change) (StateValueDocument, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkProjectLocked(ctx, doc.ProjectID); err != nil {
		return StateValueDocument{}, err
	}
	if !s.hasCard {
		return StateValueDocument{}, ErrNoCardLoaded
	}
	if s.memoryLocked().StoryID != doc.StoryID || s.turnSeq != doc.ExpectedTurnID {
		return StateValueDocument{}, ErrSessionChanged
	}
	revision, err := strconv.ParseUint(doc.Revision, 10, 64)
	if err != nil || revision == 0 {
		return StateValueDocument{}, project.ErrInvalid
	}
	if err := s.journal.SetStateField(ctx, revision, change); err != nil {
		return StateValueDocument{}, err
	}
	s.sessionRevision++
	return s.stateValueDocumentLocked(), nil
}

func (s *Server) handleGetStateValue(w http.ResponseWriter, r *http.Request) {
	doc, err := s.service.StateValueDocument(r.Context(), r.URL.Query().Get("project_id"), r.URL.Query().Get("story_id"))
	if err != nil {
		s.writeMutationError(w, err, 400)
		return
	}
	s.writeJSON(w, 200, doc)
}

func (s *Server) handleSaveStateValue(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 32*1024)
	var req struct {
		ProjectID      string              `json:"project_id"`
		StoryID        string              `json:"story_id"`
		ExpectedTurnID *int                `json:"expected_turn_id"`
		Revision       string              `json:"revision"`
		Change         *storymemory.Change `json:"change"`
	}
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(&req); err != nil {
		s.writeJSONError(w, 400, "状态值格式无效")
		return
	}
	if err := d.Decode(new(any)); err != io.EOF || req.ExpectedTurnID == nil || *req.ExpectedTurnID < 0 || req.Change == nil {
		s.writeJSONError(w, 400, "请提交完整状态值和故事版本")
		return
	}
	doc, err := s.service.SaveStateValue(r.Context(), StateValueDocument{ProjectID: req.ProjectID, StoryID: req.StoryID, ExpectedTurnID: *req.ExpectedTurnID, Revision: req.Revision}, *req.Change)
	if err != nil {
		s.writeMutationError(w, err, 400)
		return
	}
	s.writeJSON(w, 200, doc)
}
