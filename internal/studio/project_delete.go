package studio

import (
	"context"
	"github.com/danfeideliaoji/Lore/internal/project"
	"github.com/danfeideliaoji/Lore/internal/storymemory"
	"net/http"
)

func (s *Service) DeleteProject(ctx context.Context, id, storyID, revision string, expectedTurn int) (ProjectSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return ProjectSnapshot{}, storymemory.ErrClosed
	}
	if s.projects == nil || !project.IsID(id) || revision == "" || storyID == "" || expectedTurn < 0 {
		return ProjectSnapshot{}, project.ErrInvalid
	}
	if archived, err := s.projects.IsArchived(ctx, id, revision); err != nil {
		return ProjectSnapshot{}, err
	} else if archived {
		return s.projectSnapshotLocked(ctx)
	}
	if err := s.checkProjectLocked(ctx, id); err != nil {
		return ProjectSnapshot{}, err
	}
	if s.memoryLocked().StoryID != storyID || s.turnSeq != expectedTurn {
		return ProjectSnapshot{}, ErrSessionChanged
	}
	doc, err := s.projects.Get(ctx, id)
	if err != nil {
		return ProjectSnapshot{}, err
	}
	if doc.Revision != revision {
		return ProjectSnapshot{}, project.ErrConflict
	}
	items, err := s.projects.List(ctx)
	if err != nil {
		return ProjectSnapshot{}, err
	}
	replacement := ""
	for _, item := range items {
		if item.ID != id {
			replacement = item.ID
			break
		}
	}
	if replacement == "" {
		token, err := newStoryID()
		if err != nil {
			return ProjectSnapshot{}, err
		}
		replacement = "p_" + token
		if _, err = s.projects.Create(ctx, replacement, "新作品"); err != nil {
			return ProjectSnapshot{}, err
		}
	}
	// Selection is committed first. A crash before Archive leaves the old work
	// visible and the replacement selected; no deleted work is auto-migrated back.
	next, err := s.openProjectLocked(ctx, id, replacement)
	if err != nil {
		return ProjectSnapshot{}, err
	}
	if err = s.projects.Archive(ctx, id, revision); err != nil {
		return ProjectSnapshot{}, err
	}
	return next, nil
}

func (s *Server) handleDeleteProject(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ProjectID    string `json:"project_id"`
		StoryID      string `json:"story_id"`
		Revision     string `json:"revision"`
		ExpectedTurn *int   `json:"expected_turn_id"`
	}
	if !s.projectBody(w, r, &req) {
		return
	}
	if req.ExpectedTurn == nil {
		s.projectError(w, project.ErrInvalid)
		return
	}
	result, err := s.service.DeleteProject(r.Context(), req.ProjectID, req.StoryID, req.Revision, *req.ExpectedTurn)
	if err != nil {
		s.projectError(w, err)
		return
	}
	s.writeJSON(w, 200, result)
}
