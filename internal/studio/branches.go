package studio

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/danfeideliaoji/Lore/internal/sillytavern"
	"github.com/danfeideliaoji/Lore/internal/storymemory"
)

type branchRequest struct {
	ProjectID string `json:"project_id"`
	StoryID   string `json:"story_id"`
	Revision  string `json:"revision"`
	Op        string `json:"op"`
	ID        string `json:"id"`
	Name      string `json:"name"`
	Turn      *int   `json:"turn"`
}

func (s *Service) changeBranch(ctx context.Context, req branchRequest) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkProjectLocked(ctx, req.ProjectID); err != nil {
		return err
	}
	if !s.hasCard || s.memoryLocked().StoryID != req.StoryID {
		return ErrSessionChanged
	}
	rev, err := strconv.ParseUint(req.Revision, 10, 64)
	if err != nil || rev == 0 || (req.Op == "fork") != (req.Turn != nil) {
		return storymemory.ErrBranch
	}
	change := storymemory.BranchChange{Op: req.Op, ID: req.ID, Name: strings.TrimSpace(req.Name)}
	if req.Op == "fork" {
		if req.ID != "" {
			return storymemory.ErrBranch
		}
		change.ID, err = newStoryID()
		if err != nil {
			return err
		}
		change.Turn = *req.Turn
	}
	if req.Op != "fork" && req.Op != "switch" {
		return s.journal.ChangeBranch(ctx, rev, change)
	}

	target, err := s.journal.PreviewBranch(rev, change)
	if err != nil {
		return err
	}
	if target.WorldBookID != "" {
		book, err := s.worldBookLibrary.Load(ctx, target.WorldBookID)
		if err != nil {
			return err
		}
		target.Card.WorldBook = &book
	}
	if err = s.journal.ChangeBranch(ctx, rev, change); err != nil {
		return err
	}
	s.fileName = sillytavern.SourceName(target.FileName)
	s.parseRes = target.Card
	s.openingID = target.OpeningID
	s.unsuppKeys = target.UnsupportedScripts
	s.worldBookID = target.WorldBookID
	s.worldBookStore = nil
	if s.worldBookID != "" {
		s.worldBookStore = s.worldBookLibrary
	}
	s.turns = s.journal.Snapshot().Turns
	s.turnSeq = len(s.turns)
	s.sessionRevision++
	return nil
}

func (s *Server) handleBranch(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	var req branchRequest
	if !s.projectBody(w, r, &req) {
		return
	}
	if err := s.service.changeBranch(r.Context(), req); err != nil {
		if errors.Is(err, storymemory.ErrBranch) {
			s.writeJSONError(w, 400, "分支操作无效，请检查回合、分支名称和删除条件。")
			return
		}
		s.writeMutationError(w, err, 400)
		return
	}
	s.writeJSON(w, 200, map[string]bool{"success": true})
}
