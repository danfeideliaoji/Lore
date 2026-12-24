package studio

import (
	"bytes"
	"encoding/json"
	"github.com/danfeideliaoji/Lore/internal/worldbook"
	"io"
	"net/http"
)

type bookCreateRequest struct {
	worldbook.EntryFields
	StoryID   string `json:"story_id"`
	Scope     string `json:"scope"`
	BookID    string `json:"book_id"`
	RequestID string `json:"request_id"`
}

func (s *Server) handleCreateWorldBookEntry(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 8*1024*1024)
	data, err := io.ReadAll(r.Body)
	if err != nil {
		s.writeJSONError(w, 413, "新增条目请求过大或读取失败")
		return
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var req bookCreateRequest
	if err = decoder.Decode(&req); err != nil {
		s.writeBookError(w, worldbook.ErrInvalidEdit)
		return
	}
	if err = decoder.Decode(new(any)); err != io.EOF {
		s.writeBookError(w, worldbook.ErrInvalidEdit)
		return
	}
	if !s.requireBookEntryFields(w, data, "新增需提供完整条目字段") {
		return
	}
	entry, err := s.service.CreateWorldBookEntry(r.Context(), req.StoryID, req.Scope, req.BookID, req.RequestID, req.EntryFields)
	if err != nil {
		s.writeBookError(w, err)
		return
	}
	s.writeJSON(w, 200, entry)
}

func (s *Server) handleFindCreatedWorldBookEntry(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	entry, err := s.service.FindCreatedWorldBookEntry(r.Context(), q.Get("story_id"), q.Get("scope"), q.Get("book_id"), r.PathValue("request_id"))
	if err != nil {
		s.writeBookError(w, err)
		return
	}
	s.writeJSON(w, 200, entry)
}
