package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

type Config struct {
	StorePath   string
	MaxVertices int
	MaxGraphs   int
	Profile     string
	Literature  LiteratureSearcher
	Model       *ModelConfig
	ProjectDir  string
}

type Service struct {
	store       *Store
	searcher    LiteratureSearcher
	model       *ModelConfig
	maxVertices int
	maxGraphs   int
	sessionMu   sync.Mutex
	profile     string
	projectDir  string
}

func New(cfg Config) (*Service, error) {
	if cfg.StorePath == "" {
		cfg.StorePath = "agent-data/store.json"
	}
	if cfg.MaxVertices <= 0 {
		cfg.MaxVertices = 64
	}
	if cfg.MaxGraphs <= 0 {
		cfg.MaxGraphs = 20
	}
	store, err := NewStore(cfg.StorePath)
	if err != nil {
		return nil, err
	}
	searcher := cfg.Literature
	if searcher == nil {
		endpoint := os.Getenv("GRAPH_AGENT_SEARCH_URL")
		if endpoint == "" {
			endpoint = "offline"
		}
		if endpoint == "offline" {
			searcher = LocalLiteratureSearcher{}
		} else {
			searcher = NewOpenAlexSearcher(endpoint)
		}
	}
	model := cfg.Model
	if model == nil && os.Getenv("GRAPH_AGENT_MODEL_URL") != "" {
		model = &ModelConfig{URL: os.Getenv("GRAPH_AGENT_MODEL_URL"), Model: os.Getenv("GRAPH_AGENT_MODEL"), APIKey: os.Getenv("GRAPH_AGENT_API_KEY"), WireAPI: os.Getenv("GRAPH_AGENT_WIRE_API")}
	}
	if model != nil && (model.URL == "" || model.Model == "") {
		return nil, fmt.Errorf("启用模型时必须同时配置 GRAPH_AGENT_MODEL_URL 和 GRAPH_AGENT_MODEL")
	}
	if cfg.Profile == "" {
		cfg.Profile = "local"
	}
	return &Service{store: store, searcher: searcher, model: model, maxVertices: cfg.MaxVertices, maxGraphs: cfg.MaxGraphs, profile: cfg.Profile, projectDir: findProjectRoot(cfg.ProjectDir)}, nil
}

func (s *Service) Store() *Store { return s.store }

type ChatRequest struct {
	Message           string             `json:"message"`
	SessionID         string             `json:"session_id,omitempty"`
	Seed              int64              `json:"seed,omitempty"`
	Skill             string             `json:"skill,omitempty"`
	LiteratureSources []LiteratureSource `json:"literature_sources,omitempty"`
}
type ToolTrace struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}
type HighlightResult struct {
	GraphIndex      int    `json:"graph_index"`
	GraphID         string `json:"graph_id"`
	IdentifyingCode []int  `json:"identifying_code,omitempty"`
	Valid           bool   `json:"valid"`
	Error           string `json:"error,omitempty"`
	Color           string `json:"color"`
}
type ChatResponse struct {
	Reply          string            `json:"reply"`
	SessionID      string            `json:"session_id"`
	Mode           string            `json:"mode"`
	Request        GenerateRequest   `json:"request"`
	Graphs         []GraphArtifact   `json:"graphs,omitempty"`
	Literature     []LiteratureItem  `json:"literature,omitempty"`
	ArtifactIDs    []string          `json:"artifact_ids,omitempty"`
	Tools          []ToolTrace       `json:"tools,omitempty"`
	Highlights     []HighlightResult `json:"highlights,omitempty"`
	KnowledgeCards []KnowledgeCard   `json:"knowledge_cards,omitempty"`
	ActiveSkill    string            `json:"active_skill,omitempty"`
}

func (s *Service) Chat(ctx context.Context, req ChatRequest) (ChatResponse, error) {
	req.Message = strings.TrimSpace(req.Message)
	if req.Message == "" || len(req.Message) > 16000 {
		return ChatResponse{}, fmt.Errorf("消息须为 1–16000 字节")
	}
	if err := normalizeSkillRequest(&req); err != nil {
		return ChatResponse{}, err
	}
	if req.SessionID == "" {
		var err error
		req.SessionID, err = randomID()
		if err != nil {
			return ChatResponse{}, err
		}
	}
	if !regexp.MustCompile(`^[a-zA-Z0-9_-]{1,80}$`).MatchString(req.SessionID) {
		return ChatResponse{}, fmt.Errorf("session_id 格式无效")
	}
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	command, err := s.store.Save("command", "用户指令", req, map[string]string{"session_id": req.SessionID})
	if err != nil {
		return ChatResponse{}, err
	}
	var response ChatResponse
	if s.model != nil {
		response, err = s.modelChat(ctx, req)
	} else {
		response, err = s.localChat(ctx, req)
	}
	if err != nil {
		return ChatResponse{}, err
	}
	if len(response.Graphs) > 0 {
		for i := range response.Graphs {
			response.Graphs[i].Index = i + 1
		}
		if _, err := s.store.SaveWithID("session-"+req.SessionID+"-graphs", "session-graphs", "当前会话图集", response.Graphs, nil); err != nil {
			return ChatResponse{}, err
		}
	}
	response.SessionID = req.SessionID
	response.ActiveSkill = req.Skill
	response.ArtifactIDs = append(response.ArtifactIDs, command.ID)
	return response, nil
}

func (s *Service) localChat(ctx context.Context, req ChatRequest) (ChatResponse, error) {
	if req.Skill == knowledgeCardSkillName {
		return ChatResponse{Mode: "local", Reply: "文献知识卡片需要配置模型 API 才能概括内容。请配置 GRAPH_AGENT_MODEL_URL、GRAPH_AGENT_MODEL 和对应凭据后重试；可在本次请求提供文献文本，或要求模型通过文献搜索寻找资料。"}, nil
	}
	if strings.Contains(req.Message, "知识卡片") || strings.Contains(strings.ToLower(req.Message), "knowledge card") {
		return ChatResponse{Mode: "local", Reply: "此 skill 仅在你显式选择后启用。请勾选“制作文献知识卡片”，或以 $literature-knowledge-card 开头发送任务；普通文献搜索不会自动制卡。"}, nil
	}
	parsed := ParsePrompt(req.Message)
	parsed.Seed = req.Seed
	parsed.Store = true
	response := ChatResponse{Mode: "local", Request: parsed}
	if indices := highlightIndices(req.Message); len(indices) > 0 {
		return s.highlightSession(req.SessionID, indices)
	}
	if wantsLiterature(req.Message) {
		items, err := s.searcher.Search(ctx, req.Message, 5)
		if err != nil {
			response.Reply = "在线文献搜索失败：" + err.Error() + "。可设置 GRAPH_AGENT_SEARCH_URL=offline 后查看明确标注的离线参考资料。"
		} else {
			response.Literature = items
			response.Reply = fmt.Sprintf("找到 %d 条文献/参考资料，来源已标注。", len(items))
		}
		if parsed.Vertices == 0 {
			return response, nil
		}
	}
	if parsed.Vertices == 0 {
		response.Reply = "当前为本地规则模式。支持顶点数、图数量、无三角形、连通、二分图、树/无环图和边数约束。例如：生成5个8个顶点且不包含三角形的一般图。复杂自然语言与工具规划请配置模型 API；已有图可通过结构化接口调用原项目算法。"
		return response, nil
	}
	if unsupportedLocal(req.Message) {
		response.Reply = "这条请求包含本地规则尚不支持的条件。请使用结构化生成/构图 API，或配置模型 API；我没有忽略条件并返回图。"
		return response, nil
	}
	graphs, err := s.GenerateGraphsContext(ctx, parsed)
	if err != nil {
		return ChatResponse{}, err
	}
	response.Graphs = graphs
	response.Request = parsed
	response.Tools = []ToolTrace{{Name: "generate_graphs", Status: "ok"}}
	for _, g := range graphs {
		response.ArtifactIDs = append(response.ArtifactIDs, g.ID)
	}
	response.Reply = fmt.Sprintf("已生成 %d 个 %d 顶点的简单无向图，逐一验证条件且两两非同构。三角形数：%s。结果包含 SVG、DOT、边表和原图工具的 Go 构图代码。识别码栏会明确标注精确最小、贪心结果或不存在。", len(graphs), parsed.Vertices, triangleSummary(graphs))
	_, err = s.store.SaveWithID("plan-"+req.SessionID, "plan", "最近的图生成条件", parsed, nil)
	return response, err
}

var vertexPattern = regexp.MustCompile(`(?i)(\d+)\s*(?:个?\s*(?:顶点|节点)|vertices|vertex|nodes?)`)
var countPattern = regexp.MustCompile(`(?i)(\d+)\s*(?:个|张|幅)?\s*(?:连接方式不同的图|连接方式不同|(?:different\s+)?graphs?|不同的?图|一般图|简单图|图)`)

func ParsePrompt(message string) GenerateRequest {
	message = regexp.MustCompile(`[一二两三四五六七八九十]+`).ReplaceAllStringFunc(message, func(word string) string {
		digits := map[rune]int{'一': 1, '二': 2, '两': 2, '三': 3, '四': 4, '五': 5, '六': 6, '七': 7, '八': 8, '九': 9}
		value := 0
		if strings.ContainsRune(word, '十') {
			parts := strings.Split(word, "十")
			tens := 1
			if parts[0] != "" {
				tens = digits[[]rune(parts[0])[0]]
			}
			value = tens * 10
			if len(parts) > 1 && parts[1] != "" {
				value += digits[[]rune(parts[1])[0]]
			}
		} else {
			for _, r := range word {
				value = value*10 + digits[r]
			}
		}
		return strconv.Itoa(value)
	})
	lower := strings.ToLower(message)
	req := GenerateRequest{Count: 1, Connected: true}
	if match := vertexPattern.FindStringSubmatch(lower); len(match) > 1 {
		req.Vertices, _ = strconv.Atoi(match[1])
	}
	withoutVertices := vertexPattern.ReplaceAllString(lower, "")
	if match := countPattern.FindStringSubmatch(withoutVertices); len(match) > 1 {
		req.Count, _ = strconv.Atoi(match[1])
	} else if match := regexp.MustCompile(`(?:生成|创建|返回|需要|generate|create|make)\s*(\d+)\s*(?:个|张)?`).FindStringSubmatch(withoutVertices); len(match) > 1 {
		req.Count, _ = strconv.Atoi(match[1])
	}
	req.TriangleFree = regexp.MustCompile(`(?:不包含|不含|没有|无)\s*(?:3角形|三角形)|triangle[- ]free|no triangles?|without triangles?`).MatchString(lower)
	if regexp.MustCompile(`不连通|非连通|disconnected|non-connected|not connected|不要求连通|无需连通|允许非连通`).MatchString(lower) {
		req.AllowDisconnected = true
		req.Connected = false
	} else if regexp.MustCompile(`连通|connected`).MatchString(lower) {
		req.Connected = true
	}
	req.Bipartite = regexp.MustCompile(`二分图|2分图|bipartite`).MatchString(lower)
	req.Acyclic = regexp.MustCompile(`无环|树|acyclic|\btree\b`).MatchString(lower)
	if req.Acyclic && regexp.MustCompile(`树|\btree\b`).MatchString(lower) {
		req.Connected = true
		req.AllowDisconnected = false
	}
	if m := regexp.MustCompile(`(?:至少|不少于|at least)\s*(\d+)\s*(?:条边|edges?)`).FindStringSubmatch(lower); len(m) > 1 {
		req.MinEdges, _ = strconv.Atoi(m[1])
	}
	if m := regexp.MustCompile(`(?:至多|最多|不多于|at most)\s*(\d+)\s*(?:条边|edges?)`).FindStringSubmatch(lower); len(m) > 1 {
		v, _ := strconv.Atoi(m[1])
		req.MaxEdges = &v
	}
	if req.MinEdges == 0 && req.MaxEdges == nil {
		if m := regexp.MustCompile(`(\d+)\s*(?:条边|edges?)`).FindStringSubmatch(lower); len(m) > 1 {
			v, _ := strconv.Atoi(m[1])
			req.Edges = &v
		}
	}
	req.RequireIdentifyingCode = regexp.MustCompile(`(?:存在|具有|有|需要).*识别码|with.*identifying code`).MatchString(lower)
	return req
}

func unsupportedLocal(message string) bool {
	return regexp.MustCompile(`平面|哈密|欧拉|正则|色数|直径|围长|最大度|最小度|度数|planar|regular|hamilton|euler|diameter|girth|不含[四五六七八九]|不含[456789]|[456789]角形`).MatchString(strings.ToLower(message))
}
func wantsLiterature(message string) bool {
	return regexp.MustCompile(`文献|论文|参考|literature|paper`).MatchString(strings.ToLower(message))
}
func highlightIndices(message string) []int {
	lower := strings.ToLower(message)
	if !regexp.MustCompile(`高亮|标出|highlight|mark`).MatchString(lower) {
		return nil
	}
	matches := regexp.MustCompile(`(?:图|graph)\s*(\d+)`).FindAllStringSubmatch(lower, -1)
	result := make([]int, 0, len(matches))
	seen := map[int]bool{}
	for _, match := range matches {
		value, _ := strconv.Atoi(match[1])
		if value > 0 && !seen[value] {
			seen[value] = true
			result = append(result, value)
		}
	}
	return result
}
func triangleSummary(graphs []GraphArtifact) string {
	values := make([]string, len(graphs))
	for i, g := range graphs {
		values[i] = strconv.Itoa(g.TriangleCount)
	}
	return strings.Join(values, ", ")
}

func (s *Service) sessionGraphs(id string) ([]GraphArtifact, error) {
	a, ok := s.store.Get("session-" + id + "-graphs")
	if !ok {
		return nil, fmt.Errorf("当前会话没有图集，请先生成图")
	}
	data, err := json.Marshal(a.Content)
	if err != nil {
		return nil, err
	}
	var graphs []GraphArtifact
	err = json.Unmarshal(data, &graphs)
	return graphs, err
}
