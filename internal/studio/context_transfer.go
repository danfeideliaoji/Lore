package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strconv"

	"github.com/danfeideliaoji/Lore/internal/project"
	"github.com/danfeideliaoji/Lore/internal/storymemory"
	"github.com/danfeideliaoji/Lore/internal/worldbook"
)

const contextLimit = 128 << 20
const contextFormat = "story-context/v1"

type contextData struct {
	Project project.Fields            `json:"project"`
	Story   storymemory.PortableStory `json:"story"`
	Book    *worldbook.PortableBook   `json:"world_book,omitempty"`
}
type contextFile struct {
	Format string          `json:"format"`
	Digest string          `json:"sha256"`
	Data   json.RawMessage `json:"data"`
}

func contextDigest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (s *Service) exportContext(ctx context.Context, id, storyID, revision string, turn int) (contextData, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := s.checkProjectLocked(ctx, id); err != nil {
		return contextData{}, err
	}
	if !s.hasCard || s.memoryLocked().StoryID != storyID || s.turnSeq != turn {
		return contextData{}, ErrSessionChanged
	}
	doc, err := s.projects.Get(ctx, id)
	if err != nil {
		return contextData{}, err
	}
	if doc.Revision != revision {
		return contextData{}, project.ErrConflict
	}
	story, err := s.journal.ExportStory(ctx)
	if err != nil {
		return contextData{}, err
	}
	data := contextData{Project: doc.Fields, Story: story}
	if s.worldBookStore != nil {
		data.Book, err = s.worldBookStore.ExportBook(ctx, s.worldBookID)
	}
	return data, err
}

func (s *Service) importContext(ctx context.Context, current, id string, data contextData) (project.Info, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkProjectLocked(ctx, current); err != nil {
		return project.Info{}, err
	}
	storyID, err := newStoryID()
	if err != nil {
		return project.Info{}, err
	}
	return s.projects.Import(ctx, id, data.Project, func(stage, _ string) error {
		var root, bookID string
		if data.Book != nil {
			books, err := worldbook.NewStore(filepath.Join(stage, localBooks))
			if err != nil {
				return err
			}
			bookID, err = books.RestoreBook(ctx, data.Book)
			if err != nil {
				return project.ErrInvalid
			}
			root = localBooks
		}
		path := filepath.Join(stage, "stories")
		journal, err := storymemory.Open(path)
		if err != nil {
			return err
		}
		restoreErr := journal.RestoreStory(ctx, data.Story, storyID, root, bookID)
		if err = journal.Close(); err != nil {
			return err
		}
		if restoreErr != nil {
			if errors.Is(restoreErr, storymemory.ErrFull) || errors.Is(restoreErr, storymemory.ErrCommitUnknown) {
				return restoreErr
			}
			return project.ErrInvalid
		}
		// Verify that a restart can read the new hash chain before publishing it.
		_, err = storymemory.ReadSnapshot(path)
		return err
	})
}

// Bound large transfers separately from the service mutex. A slow upload
// cannot hold the story lock while the request body is still in transit.
func (s *Server) handleContext(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	select {
	case s.transfer <- struct{}{}:
		defer func() { <-s.transfer }()
	default:
		s.writeJSONError(w, 409, "正在导入或导出文件，请稍后再试")
		return
	}
	q := r.URL.Query()
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		turn, err := strconv.Atoi(q.Get("turn"))
		if err != nil {
			s.projectError(w, project.ErrInvalid)
			return
		}
		data, err := s.service.exportContext(r.Context(), q.Get("project_id"), q.Get("story_id"), q.Get("revision"), turn)
		if err != nil {
			s.projectError(w, err)
			return
		}
		payload, err := json.Marshal(data)
		if err != nil {
			s.writeJSONError(w, 500, "无法导出聊天上下文")
			return
		}
		file, err := json.Marshal(contextFile{Format: contextFormat, Digest: contextDigest(payload), Data: payload})
		if err != nil || len(file) > contextLimit {
			s.writeJSONError(w, 413, "上下文文件超过 128 MiB")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Disposition", `attachment; filename="story-context.json"`)
		w.Header().Set("Content-Length", strconv.Itoa(len(file)))
		_, _ = w.Write(file)
		return
	}
	if !project.IsID(q.Get("id")) || !project.IsID(q.Get("project_id")) {
		s.projectError(w, project.ErrInvalid)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, contextLimit)
	var file contextFile
	if err := decodeContextJSON(r.Body, &file); err != nil {
		var size *http.MaxBytesError
		if errors.As(err, &size) {
			s.writeJSONError(w, 413, "上下文文件超过 128 MiB")
			return
		}
		s.writeJSONError(w, 400, "请选择本应用导出的聊天上下文 JSON 文件")
		return
	}
	if file.Format != contextFormat || file.Digest != contextDigest(file.Data) {
		s.writeJSONError(w, 400, "上下文版本不支持或文件校验失败")
		return
	}
	var data contextData
	if decodeContextJSON(bytes.NewReader(file.Data), &data) != nil {
		s.writeJSONError(w, 400, "无法读取上下文内容")
		return
	}
	info, err := s.service.importContext(r.Context(), q.Get("project_id"), q.Get("id"), data)
	if err != nil {
		s.projectError(w, err)
		return
	}
	s.writeJSON(w, 201, info)
}

func decodeContextJSON(r io.Reader, target any) error {
	d := json.NewDecoder(r)
	d.DisallowUnknownFields()
	if err := d.Decode(target); err != nil {
		return err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		if err != nil {
			return err
		}
		return project.ErrInvalid
	}
	return nil
}
