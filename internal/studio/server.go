package studio

import (
	"encoding/json"
	"errors"
	"github.com/danfeideliaoji/Lore/internal/project"
	"github.com/danfeideliaoji/Lore/internal/storymemory"
	"io"
	"net/http"
	"strconv"
	"strings"
)

// Server exposes HTTP endpoints for the Lore web application.
type Server struct {
	service  *Service
	mux      *http.ServeMux
	transfer chan struct{}
}

// NewServer initializes HTTP routes with the given story service.
func NewServer(svc *Service) *Server {
	s := &Server{
		service:  svc,
		mux:      http.NewServeMux(),
		transfer: make(chan struct{}, 1),
	}
	s.registerRoutes()
	return s
}

// Handler returns the http.Handler for the server.
func (s *Server) Handler() http.Handler {
	return s.mux
}

func (s *Server) registerRoutes() {
	s.mux.HandleFunc("GET /", s.handleIndex)
	assets := http.FileServer(http.FS(browserAssets))
	s.mux.Handle("GET /assets/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Windows may register .mjs as text/plain; ES modules require a JS MIME.
		if strings.HasSuffix(r.URL.Path, ".js") || strings.HasSuffix(r.URL.Path, ".mjs") {
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		}
		assets.ServeHTTP(w, r)
	}))
	s.mux.HandleFunc("POST /api/card/upload", s.handleUploadCard)
	s.mux.HandleFunc("GET /api/session", s.handleGetSession)
	s.mux.HandleFunc("POST /api/branches", s.handleBranch)
	s.mux.HandleFunc("GET /api/memory", s.handleGetMemory)
	s.mux.HandleFunc("POST /api/config", s.handleUpdateConfig)
	s.mux.HandleFunc("POST /api/action", s.handleSendAction)
	s.mux.HandleFunc("POST /api/restart", s.handleRestart)
	s.mux.HandleFunc("GET /api/projects", s.handleProjects)
	s.mux.HandleFunc("GET /api/project/context", s.handleContext)
	s.mux.HandleFunc("POST /api/project/context", s.handleContext)
	s.mux.HandleFunc("POST /api/projects", s.handleCreateProject)
	s.mux.HandleFunc("GET /api/project", s.handleProject)
	s.mux.HandleFunc("PUT /api/project", s.handleSaveProject)
	s.mux.HandleFunc("DELETE /api/project", s.handleDeleteProject)
	s.mux.HandleFunc("GET /api/project/character", s.handleGetCharacter)
	s.mux.HandleFunc("PUT /api/project/character", s.handleSaveCharacter)
	s.mux.HandleFunc("GET /api/story/state-schema", s.handleGetStateSchema)
	s.mux.HandleFunc("PUT /api/story/state-schema", s.handleSaveStateSchema)
	s.mux.HandleFunc("GET /api/story/state-value", s.handleGetStateValue)
	s.mux.HandleFunc("PUT /api/story/state-value", s.handleSaveStateValue)
	s.mux.HandleFunc("POST /api/project/open", s.handleOpenProject)
	s.mux.HandleFunc("GET /api/project/worldbooks", s.handleImportProjectBooks)
	s.mux.HandleFunc("POST /api/project/worldbook", s.handleBindProjectBook)
	s.mux.HandleFunc("GET /api/worldbooks", s.handleWorldBooks)
	s.mux.HandleFunc("GET /api/worldbook", s.handleWorldBook)
	s.mux.HandleFunc("GET /api/worldbook/entries/{index}", s.handleWorldBookEntry)
	s.mux.HandleFunc("PUT /api/worldbook/entries/{index}", s.handleSaveWorldBookEntry)
	s.mux.HandleFunc("POST /api/worldbook/entries", s.handleCreateWorldBookEntry)
	s.mux.HandleFunc("GET /api/worldbook/entry-requests/{request_id}", s.handleFindCreatedWorldBookEntry)
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(IndexHTML))
}

func (s *Server) handleUploadCard(w http.ResponseWriter, r *http.Request) {
	// Support max 16 MiB upload (sillytavern PNG max limit)
	if err := r.ParseMultipartForm(16 * 1024 * 1024); err != nil {
		s.writeJSONError(w, http.StatusBadRequest, "文件过大或格式无效: "+err.Error())
		return
	}

	file, header, err := r.FormFile("card")
	if err != nil {
		s.writeJSONError(w, http.StatusBadRequest, "缺少上传文件 (field name: 'card')")
		return
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, 16*1024*1024))
	if err != nil {
		s.writeJSONError(w, http.StatusInternalServerError, "读取文件失败: "+err.Error())
		return
	}

	var state *SessionState
	if s.service.GetSession().Project != nil {
		expectedTurn, parseErr := strconv.Atoi(r.FormValue("expected_turn_id"))
		if parseErr != nil || expectedTurn < 0 {
			s.writeJSONError(w, 400, "缺少换卡的故事版本，请重新读取作品")
			return
		}
		state, err = s.service.LoadProjectCard(r.Context(), header.Filename, data, r.FormValue("project_id"), r.FormValue("story_id"), expectedTurn)
	} else {
		state, err = s.service.LoadCardSession(r.Context(), header.Filename, data, nil, "")
	}
	if err != nil {
		s.writeMutationError(w, err, http.StatusUnprocessableEntity)
		return
	}

	s.writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"card":    state.Card,
		"memory":  state.Memory,
	})
}

func (s *Server) handleGetSession(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, http.StatusOK, s.service.GetSession())
}

type updateConfigRequest struct {
	APIBase         string `json:"api_base"`
	Model           string `json:"model"`
	APIKey          string `json:"api_key"`
	ClearAPIKey     bool   `json:"clear_api_key"`
	PlanningEnabled *bool  `json:"planning_enabled"`
	MaxTurnCalls    *int   `json:"max_turn_calls"`
}

func (s *Server) handleUpdateConfig(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16*1024)
	var req updateConfigRequest
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		s.writeJSONError(w, http.StatusBadRequest, "解析请求参数失败: "+err.Error())
		return
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		s.writeJSONError(w, http.StatusBadRequest, "需提供单个模型配置 JSON 对象")
		return
	}
	if req.ClearAPIKey && strings.TrimSpace(req.APIKey) != "" {
		s.writeJSONError(w, http.StatusBadRequest, "不能同时设置和清除模型密钥")
		return
	}

	if err := s.service.ConfigureModelAndTurnContext(r.Context(), strings.TrimSpace(req.APIBase), strings.TrimSpace(req.Model), strings.TrimSpace(req.APIKey), req.ClearAPIKey, req.PlanningEnabled, req.MaxTurnCalls); err != nil {
		if errors.Is(err, ErrModelConfigUnknown) {
			s.writeJSON(w, 503, map[string]any{"success": false, "config_save_unknown": true, "error": err.Error()})
			return
		}
		if errors.Is(err, ErrModelConfigPersist) {
			s.writeJSONError(w, 500, err.Error())
			return
		}
		s.writeMutationError(w, err, http.StatusBadRequest)
		return
	}

	s.writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"message": "模型配置已更新",
	})
}

func (s *Server) handleGetMemory(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, http.StatusOK, s.service.Memory())
}

func (s *Server) handleSendAction(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16*1024)
	var req ActionRequest
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			s.writeJSONError(w, http.StatusRequestEntityTooLarge, "行动请求过大")
			return
		}
		s.writeJSONError(w, http.StatusBadRequest, "解析请求参数失败: "+err.Error())
		return
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			s.writeJSONError(w, http.StatusRequestEntityTooLarge, "行动请求过大")
			return
		}
		s.writeJSONError(w, http.StatusBadRequest, "需提供单个 JSON 对象")
		return
	}

	action := strings.TrimSpace(req.Action)
	if action == "" {
		s.writeJSONError(w, http.StatusBadRequest, "玩家行动内容不能为空")
		return
	}

	req.Action = action
	w.Header().Add("Vary", "Accept")
	if wantsActionStream(r.Header.Get("Accept")) {
		s.handleActionStream(w, r, req)
		return
	}
	turn, err := s.service.SendActionRequest(r.Context(), req)
	if err != nil {
		if errors.Is(err, project.ErrUnknown) || errors.Is(err, project.ErrClosed) || errors.Is(err, project.ErrFull) {
			s.projectError(w, err)
			return
		}
		if errors.Is(err, ErrSessionChanged) || errors.Is(err, storymemory.ErrConflict) || errors.Is(err, ErrBusy) {
			s.writeJSONError(w, http.StatusConflict, err.Error())
			return
		}
		if errors.Is(err, errTurnContextBudget) {
			s.writeJSONError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		if errors.Is(err, ErrNoCardLoaded) || errors.Is(err, ErrInvalidActionRequest) {
			s.writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		if errors.Is(err, ErrLLMNotConfigured) || errors.Is(err, storymemory.ErrClosed) {
			s.writeJSONError(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		if errors.Is(err, storymemory.ErrCommitUnknown) || errors.Is(err, storymemory.ErrFull) {
			s.writeMutationError(w, err, http.StatusInternalServerError)
			return
		}
		s.writeJSONError(w, http.StatusInternalServerError, "调用语言模型失败: "+err.Error())
		return
	}

	s.writeJSON(w, http.StatusOK, map[string]interface{}{
		"success":  true,
		"turn":     turn,
		"story_id": req.StoryID,
	})
}

func (s *Server) handleRestart(w http.ResponseWriter, r *http.Request) {
	var state *SessionState
	var err error
	projectSession := s.service.GetSession().Project != nil
	var req struct {
		ProjectID string  `json:"project_id"`
		StoryID   string  `json:"story_id"`
		OpeningID *string `json:"opening_id,omitempty"`
	}
	if projectSession || r.ContentLength != 0 {
		if !s.projectBody(w, r, &req) {
			return
		}
	}
	if projectSession {
		if req.OpeningID != nil {
			state, err = s.service.RestartProjectOpening(req.ProjectID, req.StoryID, *req.OpeningID)
		} else {
			state, err = s.service.RestartProjectStory(req.ProjectID, req.StoryID)
		}
	} else {
		if req.OpeningID != nil {
			state, err = s.service.RestartProjectOpening("", req.StoryID, *req.OpeningID)
		} else {
			state, err = s.service.RestartStorySession()
		}
	}
	if err != nil {
		s.writeMutationError(w, err, http.StatusBadRequest)
		return
	}

	s.writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"message": "故事已重开",
		"memory":  state.Memory,
	})
}

func (s *Server) writeJSON(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func (s *Server) writeJSONError(w http.ResponseWriter, status int, message string) {
	s.writeJSON(w, status, map[string]interface{}{
		"success": false,
		"error":   message,
	})
}

func (s *Server) writeMutationError(w http.ResponseWriter, err error, fallback int) {
	if errors.Is(err, ErrBusy) {
		s.writeJSONError(w, 409, err.Error())
		return
	}
	if errors.Is(err, storymemory.ErrCommitUnknown) || errors.Is(err, project.ErrUnknown) {
		s.writeJSON(w, http.StatusServiceUnavailable, map[string]any{"success": false, "commit_unknown": true, "error": err.Error()})
		return
	}
	if errors.Is(err, storymemory.ErrFull) || errors.Is(err, project.ErrFull) {
		s.writeJSONError(w, http.StatusInsufficientStorage, err.Error())
		return
	}
	if errors.Is(err, storymemory.ErrClosed) || errors.Is(err, project.ErrClosed) {
		s.writeJSONError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	if errors.Is(err, storymemory.ErrConflict) || errors.Is(err, ErrSessionChanged) {
		s.writeJSONError(w, http.StatusConflict, err.Error())
		return
	}
	s.writeJSONError(w, fallback, err.Error())
}
