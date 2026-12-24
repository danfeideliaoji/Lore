package studio

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strconv"

	"github.com/danfeideliaoji/Lore/internal/project"
	"github.com/danfeideliaoji/Lore/internal/storymemory"
)

type StateSchemaDocument struct {
	ProjectID      string                  `json:"project_id"`
	StoryID        string                  `json:"story_id"`
	ExpectedTurnID int                     `json:"expected_turn_id"`
	Revision       string                  `json:"revision"`
	Schema         storymemory.StateSchema `json:"schema"`
}

func (s *Service) stateSchemaDocumentLocked() StateSchemaDocument {
	snap := s.journal.Snapshot()
	schema := storymemory.StateSchema{Fields: []storymemory.StateField{}}
	if snap.State.Schema != nil {
		schema = *snap.State.Schema
	}
	return StateSchemaDocument{s.projectID, snap.Session.StoryID, s.turnSeq, strconv.FormatUint(snap.Revision, 10), schema}
}

func (s *Service) StateSchemaDocument(ctx context.Context, projectID, storyID string) (StateSchemaDocument, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		return StateSchemaDocument{}, storymemory.ErrClosed
	}
	if err := ctx.Err(); err != nil {
		return StateSchemaDocument{}, err
	}
	if s.projects == nil || !s.hasCard {
		return StateSchemaDocument{}, ErrNoCardLoaded
	}
	if s.projectID != projectID || s.memoryLocked().StoryID != storyID {
		return StateSchemaDocument{}, ErrSessionChanged
	}
	return s.stateSchemaDocumentLocked(), nil
}

func (s *Service) SaveStateSchema(ctx context.Context, doc StateSchemaDocument) (StateSchemaDocument, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkProjectLocked(ctx, doc.ProjectID); err != nil {
		return StateSchemaDocument{}, err
	}
	if !s.hasCard {
		return StateSchemaDocument{}, ErrNoCardLoaded
	}
	if s.memoryLocked().StoryID != doc.StoryID {
		return StateSchemaDocument{}, ErrSessionChanged
	}
	revision, err := strconv.ParseUint(doc.Revision, 10, 64)
	if err != nil || revision == 0 || doc.Schema.Validate() != nil {
		return StateSchemaDocument{}, project.ErrInvalid
	}
	current := s.stateSchemaDocumentLocked()
	if reflect.DeepEqual(current.Schema, doc.Schema) {
		return current, nil
	}
	if s.turnSeq != doc.ExpectedTurnID {
		return StateSchemaDocument{}, ErrSessionChanged
	}
	if err := s.journal.UpdateStateSchema(ctx, revision, doc.Schema); err != nil {
		return StateSchemaDocument{}, err
	}
	s.sessionRevision++
	return s.stateSchemaDocumentLocked(), nil
}

func (s *Server) handleGetStateSchema(w http.ResponseWriter, r *http.Request) {
	doc, err := s.service.StateSchemaDocument(r.Context(), r.URL.Query().Get("project_id"), r.URL.Query().Get("story_id"))
	if err != nil {
		s.writeMutationError(w, err, 400)
		return
	}
	s.writeJSON(w, 200, doc)
}

func (s *Server) handleSaveStateSchema(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64*1024)
	var req struct {
		ProjectID      string                   `json:"project_id"`
		StoryID        string                   `json:"story_id"`
		ExpectedTurnID *int                     `json:"expected_turn_id"`
		Revision       string                   `json:"revision"`
		Schema         *storymemory.StateSchema `json:"schema"`
	}
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(&req); err != nil {
		s.writeJSONError(w, 400, "状态模板格式无效")
		return
	}
	if err := d.Decode(new(any)); err != io.EOF || req.ExpectedTurnID == nil || *req.ExpectedTurnID < 0 || req.Schema == nil {
		s.writeJSONError(w, 400, "请提交完整状态模板及故事版本")
		return
	}
	doc, err := s.service.SaveStateSchema(r.Context(), StateSchemaDocument{req.ProjectID, req.StoryID, *req.ExpectedTurnID, req.Revision, *req.Schema})
	if err != nil {
		s.writeMutationError(w, err, 400)
		return
	}
	s.writeJSON(w, 200, doc)
}
