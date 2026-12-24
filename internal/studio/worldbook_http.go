package studio

import (
	"bytes"
	"encoding/json"
	"errors"
	"github.com/danfeideliaoji/Lore/internal/project"
	"github.com/danfeideliaoji/Lore/internal/storymemory"
	"github.com/danfeideliaoji/Lore/internal/worldbook"
	"io"
	"net/http"
	"os"
	"strconv"
)

func (s *Server) handleWorldBooks(w http.ResponseWriter, r *http.Request) {
	result, err := s.service.WorldBooks(r.Context(), r.URL.Query().Get("story_id"))
	if err != nil {
		s.writeBookError(w, err)
		return
	}
	s.writeJSON(w, 200, result)
}
func (s *Server) handleWorldBook(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	offset, limit := 0, 30
	var err error
	if q.Get("offset") != "" {
		offset, err = strconv.Atoi(q.Get("offset"))
		if err != nil {
			s.writeBookError(w, worldbook.ErrInvalidEdit)
			return
		}
	}
	if q.Get("limit") != "" {
		limit, err = strconv.Atoi(q.Get("limit"))
		if err != nil {
			s.writeBookError(w, worldbook.ErrInvalidEdit)
			return
		}
	}
	result, err := s.service.WorldBookEntries(r.Context(), q.Get("story_id"), q.Get("scope"), q.Get("book_id"), q.Get("q"), offset, limit)
	if err != nil {
		s.writeBookError(w, err)
		return
	}
	s.writeJSON(w, 200, result)
}
func (s *Server) handleWorldBookEntry(w http.ResponseWriter, r *http.Request) {
	index, err := strconv.Atoi(r.PathValue("index"))
	if err != nil {
		s.writeBookError(w, worldbook.ErrInvalidEdit)
		return
	}
	q := r.URL.Query()
	result, err := s.service.WorldBookEntry(r.Context(), q.Get("story_id"), q.Get("scope"), q.Get("book_id"), index)
	if err != nil {
		s.writeBookError(w, err)
		return
	}
	s.writeJSON(w, 200, result)
}

type bookEditRequest struct {
	worldbook.EntryFields
	StoryID  string `json:"story_id"`
	Scope    string `json:"scope"`
	BookID   string `json:"book_id"`
	Revision string `json:"revision"`
}

func (s *Server) handleSaveWorldBookEntry(w http.ResponseWriter, r *http.Request) {
	index, err := strconv.Atoi(r.PathValue("index"))
	if err != nil {
		s.writeBookError(w, worldbook.ErrInvalidEdit)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8*1024*1024)
	data, readErr := io.ReadAll(r.Body)
	if readErr != nil {
		s.writeJSONError(w, 413, "条目保存请求过大或读取失败")
		return
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var req bookEditRequest
	if err = decoder.Decode(&req); err != nil {
		s.writeJSONError(w, 400, "条目参数无效或请求过大")
		return
	}
	if err = decoder.Decode(new(any)); err != io.EOF {
		s.writeBookError(w, worldbook.ErrInvalidEdit)
		return
	}
	if !s.requireBookEntryFields(w, data, "保存需提供完整条目字段") {
		return
	}
	result, err := s.service.SaveWorldBookEntry(r.Context(), req.StoryID, req.Scope, req.BookID, index, req.Revision, req.EntryFields)
	if err != nil {
		s.writeBookError(w, err)
		return
	}
	s.writeJSON(w, 200, result)
}

func (s *Server) requireBookEntryFields(w http.ResponseWriter, data []byte, missingMessage string) bool {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		s.writeBookError(w, worldbook.ErrInvalidEdit)
		return false
	}
	for _, name := range []string{"name", "keys", "secondary_keys", "enabled", "content"} {
		if _, ok := fields[name]; !ok {
			s.writeJSONError(w, 400, missingMessage)
			return false
		}
	}
	for _, name := range []string{"name", "content"} {
		if bytes.Equal(bytes.TrimSpace(fields[name]), []byte("null")) {
			s.writeBookError(w, worldbook.ErrInvalidEdit)
			return false
		}
	}
	return true
}

func (s *Server) writeBookError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, project.ErrUnknown), errors.Is(err, project.ErrClosed), errors.Is(err, project.ErrFull):
		s.projectError(w, err)
	case errors.Is(err, worldbook.ErrEditUnknown):
		s.writeJSON(w, 503, map[string]any{"error": err.Error(), "save_unknown": true})
	case errors.Is(err, worldbook.ErrEditConflict), errors.Is(err, worldbook.ErrEditBusy), errors.Is(err, ErrBusy), errors.Is(err, ErrSessionChanged):
		s.writeJSONError(w, 409, err.Error())
	case errors.Is(err, worldbook.ErrEntryNotFound), errors.Is(err, worldbook.ErrNoWorldBook), errors.Is(err, os.ErrNotExist):
		s.writeJSONError(w, 404, err.Error())
	case errors.Is(err, worldbook.ErrInvalidEdit):
		s.writeJSONError(w, 400, err.Error())
	case errors.Is(err, worldbook.ErrEditCapacity):
		s.writeJSONError(w, 507, err.Error())
	case errors.Is(err, storymemory.ErrClosed), errors.Is(err, storymemory.ErrCommitUnknown):
		s.writeMutationError(w, err, 503)
	default:
		s.writeJSONError(w, 500, err.Error())
	}
}
