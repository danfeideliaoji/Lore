package studio

import (
	"encoding/json"
	"errors"
	"github.com/danfeideliaoji/Lore/internal/project"
	"io"
	"net/http"
	"os"
)

func (s *Server) projectBody(w http.ResponseWriter, r *http.Request, value any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, project.MaxDocumentBytes+4096)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		s.projectError(w, project.ErrInvalid)
		return false
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		s.projectError(w, project.ErrInvalid)
		return false
	}
	return true
}
func (s *Server) projectError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, project.ErrUnknown):
		s.writeJSON(w, 503, map[string]any{"error": err.Error(), "commit_unknown": true})
	case errors.Is(err, project.ErrConflict):
		s.writeJSONError(w, 409, err.Error())
	case errors.Is(err, project.ErrInvalid):
		s.writeJSONError(w, 400, err.Error())
	case errors.Is(err, project.ErrFull):
		s.writeJSONError(w, 507, err.Error())
	case errors.Is(err, project.ErrClosed):
		s.writeJSONError(w, 503, err.Error())
	case os.IsNotExist(err):
		s.writeJSONError(w, 404, "作品不存在")
	default:
		s.writeMutationError(w, err, 500)
	}
}
func (s *Server) handleProjects(w http.ResponseWriter, r *http.Request) {
	v, err := s.service.Projects(r.Context())
	if err != nil {
		s.projectError(w, err)
		return
	}
	s.writeJSON(w, 200, v)
}
func (s *Server) handleProject(w http.ResponseWriter, r *http.Request) {
	v, err := s.service.Project(r.Context())
	if err != nil {
		s.projectError(w, err)
		return
	}
	s.writeJSON(w, 200, v)
}
func (s *Server) handleCreateProject(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID        string `json:"id"`
		Title     string `json:"title"`
		CurrentID string `json:"current_project_id"`
	}
	if !s.projectBody(w, r, &req) {
		return
	}
	v, err := s.service.CreateProject(r.Context(), req.CurrentID, req.ID, req.Title)
	if err != nil {
		s.projectError(w, err)
		return
	}
	s.writeJSON(w, 200, v)
}
func (s *Server) handleOpenProject(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID        string `json:"project_id"`
		CurrentID string `json:"expected_project_id"`
	}
	if !s.projectBody(w, r, &req) {
		return
	}
	v, err := s.service.OpenProject(r.Context(), req.CurrentID, req.ID)
	if err != nil {
		s.projectError(w, err)
		return
	}
	s.writeJSON(w, 200, v)
}
func (s *Server) handleSaveProject(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID       string         `json:"project_id"`
		Revision string         `json:"revision"`
		Fields   project.Fields `json:"fields"`
	}
	if !s.projectBody(w, r, &req) {
		return
	}
	v, err := s.service.SaveProject(r.Context(), req.ID, req.Revision, req.Fields)
	if err != nil {
		s.projectError(w, err)
		return
	}
	s.writeJSON(w, 200, v)
}
func (s *Server) handleImportProjectBooks(w http.ResponseWriter, r *http.Request) {
	v, err := s.service.ImportProjectBooks(r.Context())
	if err != nil {
		s.projectError(w, err)
		return
	}
	s.writeJSON(w, 200, map[string]any{"books": v})
}
func (s *Server) handleBindProjectBook(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID     string `json:"project_id"`
		BookID string `json:"book_id"`
	}
	if !s.projectBody(w, r, &req) {
		return
	}
	v, err := s.service.BindProjectBook(r.Context(), req.ID, req.BookID)
	if err != nil {
		s.projectError(w, err)
		return
	}
	s.writeJSON(w, 200, v)
}
