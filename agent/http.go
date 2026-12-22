package agent

import (
	"embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"strings"
	"time"
)

//go:embed static/*
var webFiles embed.FS

func (s *Service) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handleIndex)
	static, _ := fs.Sub(webFiles, "static")
	mux.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.FS(static))))
	mux.HandleFunc("/api/sessions/", s.handleSession)
	mux.HandleFunc("/api/health", s.handleHealth)
	mux.HandleFunc("/api/chat", s.handleChat)
	mux.HandleFunc("/api/graphs/generate", s.handleGenerate)
	mux.HandleFunc("/api/graphs/analyze", s.handleAnalyze)
	mux.HandleFunc("/api/search", s.handleSearch)
	mux.HandleFunc("/api/store", s.handleStore)
	mux.HandleFunc("/api/store/", s.handleStoreItem)
	mux.HandleFunc("/api/programs", s.handlePrograms)
	mux.HandleFunc("/api/programs/package", s.handlePackageProgram)
	mux.HandleFunc("/api/openapi.json", s.handleOpenAPI)
	return withCORS(mux)
}

func (s *Service) handleSession(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w)
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/api/sessions/")
	graphs, err := s.sessionGraphs(id)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"session_id": id, "graphs": graphs})
}

func (s *Service) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	data, err := webFiles.ReadFile("static/index.html")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(data)
}

func (s *Service) handleHealth(w http.ResponseWriter, _ *http.Request) {
	mode, model := "local", ""
	if s.model != nil {
		mode, model = "model", s.model.Model
	}
	searchMode := "online"
	if _, ok := s.searcher.(LocalLiteratureSearcher); ok {
		searchMode = "offline-references"
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "service": "identifying-code-graph-agent", "mode": mode, "model": model, "profile": s.profile, "search_mode": searchMode, "max_vertices": s.maxVertices, "max_graphs": s.maxGraphs})
}

func (s *Service) handleChat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w)
		return
	}
	var request ChatRequest
	if err := decodeJSON(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	response, err := s.Chat(r.Context(), request)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, response)
}

func (s *Service) handleGenerate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w)
		return
	}
	var request GenerateRequest
	if err := decodeJSON(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	graphs, err := s.GenerateGraphsContext(r.Context(), request)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if request.SessionID == "" {
		request.SessionID, err = randomID()
		if err != nil {
			writeError(w, 500, err)
			return
		}
	}
	if _, err := s.store.SaveWithID("session-"+request.SessionID+"-graphs", "session-graphs", "当前会话图集", graphs, nil); err != nil {
		writeError(w, 400, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"graphs": graphs, "count": len(graphs), "session_id": request.SessionID})
}

func (s *Service) handleAnalyze(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w)
		return
	}
	var request AnalyzeRequest
	if err := decodeJSON(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	result, err := s.AnalyzeGraph(request)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Service) handleSearch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w)
		return
	}
	var request struct {
		Query string `json:"query"`
		Limit int    `json:"limit"`
	}
	if err := decodeJSON(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if strings.TrimSpace(request.Query) == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("query cannot be empty"))
		return
	}
	items, err := s.searcher.Search(r.Context(), request.Query, request.Limit)
	if err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": items, "count": len(items)})
}

func (s *Service) handleStore(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{"artifacts": s.store.List(r.URL.Query().Get("kind"))})
	case http.MethodPost:
		var request struct {
			ID       string            `json:"id"`
			Kind     string            `json:"kind"`
			Name     string            `json:"name"`
			Content  json.RawMessage   `json:"content"`
			Metadata map[string]string `json:"metadata"`
		}
		if err := decodeJSON(r, &request); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		if strings.TrimSpace(request.Kind) == "" {
			writeError(w, http.StatusBadRequest, fmt.Errorf("kind cannot be empty"))
			return
		}
		var content any
		if len(request.Content) > 0 {
			if err := json.Unmarshal(request.Content, &content); err != nil {
				writeError(w, http.StatusBadRequest, err)
				return
			}
		}
		var artifact Artifact
		var err error
		if request.ID == "" {
			artifact, err = s.store.Save(request.Kind, request.Name, content, request.Metadata)
		} else {
			artifact, err = s.store.SaveWithID(request.ID, request.Kind, request.Name, content, request.Metadata)
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusCreated, artifact)
	default:
		methodNotAllowed(w)
	}
}

func (s *Service) handleStoreItem(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/download") {
		id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/store/"), "/download")
		artifact, ok := s.store.Get(id)
		if !ok {
			http.NotFound(w, r)
			return
		}
		if artifact.Kind != "program" || artifact.Metadata["format"] != "zip" {
			writeError(w, http.StatusBadRequest, fmt.Errorf("artifact is not a stored program ZIP"))
			return
		}
		data, err := json.Marshal(artifact.Content)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		var pkg StoredProgramPackage
		if err := json.Unmarshal(data, &pkg); err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		archive, err := base64.StdEncoding.DecodeString(pkg.ArchiveBase64)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", `attachment; filename="project-program-copy.zip"`)
		_, _ = w.Write(archive)
		return
	}
	id, err := url.PathUnescape(strings.TrimPrefix(r.URL.Path, "/api/store/"))
	if err != nil || id == "" {
		http.NotFound(w, r)
		return
	}
	switch r.Method {
	case http.MethodGet:
		artifact, ok := s.store.Get(id)
		if !ok {
			http.NotFound(w, r)
			return
		}
		writeJSON(w, http.StatusOK, artifact)
	case http.MethodDelete:
		deleted, err := s.store.Delete(id)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		if !deleted {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		methodNotAllowed(w)
	}
}

func (s *Service) handlePrograms(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w)
		return
	}
	if name := r.URL.Query().Get("path"); name != "" {
		source, err := s.ProjectSource(name)
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"path": name, "source": source})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"programs": projectProgramList(), "behavior_rules": behaviorRules})
}

func (s *Service) handlePackageProgram(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w)
		return
	}
	var request ProgramPackageRequest
	if err := decodeJSON(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	artifact, err := s.PackageProgram(request)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusCreated, artifact)
}

func (s *Service) handleOpenAPI(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"openapi": "3.0.3",
		"info":    map[string]any{"title": "Identifying Code Graph Agent API", "version": "0.1.0"},
		"paths": map[string]any{
			"/api/chat":                map[string]any{"post": map[string]any{"summary": "对话式规划并执行图任务"}},
			"/api/graphs/generate":     map[string]any{"post": map[string]any{"summary": "生成满足约束的图"}},
			"/api/graphs/analyze":      map[string]any{"post": map[string]any{"summary": "调用原图算法分析已有图"}},
			"/api/search":              map[string]any{"post": map[string]any{"summary": "搜索图论文献"}},
			"/api/store":               map[string]any{"get": map[string]any{"summary": "列出存储器内容"}, "post": map[string]any{"summary": "保存任意 JSON 内容"}},
			"/api/store/{id}":          map[string]any{"get": map[string]any{"summary": "读取内容"}, "delete": map[string]any{"summary": "删除内容"}},
			"/api/programs":            map[string]any{"get": map[string]any{"summary": "List reusable project algorithms or read one allowlisted source file"}},
			"/api/programs/package":    map[string]any{"post": map[string]any{"summary": "Copy and adapt a project algorithm into a stored ZIP without execution"}},
			"/api/store/{id}/download": map[string]any{"get": map[string]any{"summary": "Download a stored copied-program ZIP"}},
		},
	})
}

func decodeJSON(r *http.Request, target any) error {
	defer r.Body.Close()
	data, err := io.ReadAll(io.LimitReader(r.Body, (2<<20)+1))
	if err != nil {
		return err
	}
	if len(data) > 2<<20 {
		return fmt.Errorf("请求超过 2 MiB")
	}
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return fmt.Errorf("请求必须是单个 JSON 对象")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]any{"error": err.Error()})
}

func methodNotAllowed(w http.ResponseWriter) {
	w.Header().Set("Allow", "GET, POST, DELETE")
	writeError(w, http.StatusMethodNotAllowed, fmt.Errorf("method not allowed"))
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		if origin := r.Header.Get("Origin"); origin != "" {
			parsed, err := url.Parse(origin)
			if err != nil || parsed.Host != r.Host {
				writeError(w, http.StatusForbidden, fmt.Errorf("仅接受同源浏览器请求"))
				return
			}
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ListenAndServe is a convenience for embedding the agent in a small program.
func (s *Service) ListenAndServe(addr string) error {
	server := &http.Server{Addr: addr, Handler: s.Handler(), ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 210 * time.Second}
	return server.ListenAndServe()
}
