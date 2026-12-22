package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func testService(t *testing.T) *Service {
	t.Helper()
	path := filepath.Join(t.TempDir(), "store.json")
	service, err := New(Config{StorePath: path, Literature: LocalLiteratureSearcher{}})
	if err != nil {
		t.Fatal(err)
	}
	return service
}

func TestParsePrompt(t *testing.T) {
	req := ParsePrompt("生成5个连接方式不同的8个顶点但是不包含三角形的一般图")
	if req.Vertices != 8 || req.Count != 5 || !req.TriangleFree || !req.Connected || req.AllowDisconnected {
		t.Fatalf("unexpected parsed request: %+v", req)
	}
	nonconnected := ParsePrompt("生成4个8顶点的非连通图")
	if nonconnected.Connected || !nonconnected.AllowDisconnected {
		t.Fatalf("explicit nonconnected request was ignored: %+v", nonconnected)
	}
}

func TestGenerateTriangleFreeDistinctGraphs(t *testing.T) {
	service := testService(t)
	graphs, err := service.GenerateGraphs(GenerateRequest{Vertices: 8, Count: 5, TriangleFree: true, Seed: 42, Store: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(graphs) != 5 {
		t.Fatalf("expected five graphs, got %d", len(graphs))
	}
	seen := make(map[string]bool)
	for _, graph := range graphs {
		if !graph.Connected {
			t.Fatalf("default graph generation must be connected: %+v", graph.Edges)
		}
		if !graph.Connected {
			t.Fatalf("default graph generation must be connected: %+v", graph.Edges)
		}
		if graph.TriangleCount != 0 {
			t.Fatalf("graph contains triangles: %+v", graph)
		}
		key, _ := json.Marshal(graph.Edges)
		if seen[string(key)] {
			t.Fatalf("duplicate edge set: %s", key)
		}
		seen[string(key)] = true
		if graph.DOT == "" || len(graph.Vertices) != 8 {
			t.Fatalf("incomplete graph artifact: %+v", graph)
		}
	}
	for i := range graphs {
		for j := i + 1; j < len(graphs); j++ {
			same, decided := isomorphic(context.Background(), adjacency(8, graphs[i].Edges), adjacency(8, graphs[j].Edges))
			if same || !decided {
				t.Fatalf("graphs %d and %d are not proven distinct", i, j)
			}
		}
	}
	if len(service.Store().List("graph")) != 5 {
		t.Fatalf("expected stored graph artifacts")
	}
}

func TestFollowUpHighlightsExistingSessionGraphs(t *testing.T) {
	s := testService(t)
	first, err := s.Chat(context.Background(), ChatRequest{Message: "生成5个8个顶点且不包含三角形的一般图", Seed: 9})
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.Chat(context.Background(), ChatRequest{Message: "高亮图1和图2的识别码", SessionID: first.SessionID})
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Highlights) != 2 || len(second.Graphs) != 5 {
		t.Fatalf("missing highlight response: %+v", second)
	}
	for i, g := range second.Graphs {
		if g.ID != first.Graphs[i].ID || !reflect.DeepEqual(g.Edges, first.Graphs[i].Edges) || !reflect.DeepEqual(g.Vertices, first.Graphs[i].Vertices) {
			t.Fatal("followup changed graph structure")
		}
		if i < 2 && g.IdentifyingCodeValid {
			if !reflect.DeepEqual(g.HighlightVertices, g.IdentifyingCode) || g.HighlightColor == "" || !strings.Contains(g.DOT, "fillcolor") {
				t.Fatal("code was not highlighted")
			}
		}
		if i >= 2 && len(g.HighlightVertices) > 0 {
			t.Fatal("highlight applied to the wrong graph")
		}
	}
	if _, err = s.Chat(context.Background(), ChatRequest{Message: "高亮图1和图2的识别码", SessionID: "another-session"}); err == nil {
		t.Fatal("session isolation missing")
	}
	reopened, err := New(Config{StorePath: s.store.path})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = reopened.Chat(context.Background(), ChatRequest{Message: "高亮图1和图2的识别码", SessionID: first.SessionID}); err != nil {
		t.Fatal("session did not survive restart:", err)
	}
}

func TestHighlightKnownCodesAndNoCodeCase(t *testing.T) {
	s := testService(t)
	a, _ := buildGraphArtifact(4, []GraphEdge{{Source: 1, Target: 2}, {Source: 2, Target: 3}, {Source: 3, Target: 4}, {Source: 4, Target: 1}}, 1)
	b, _ := buildGraphArtifact(2, []GraphEdge{{Source: 1, Target: 2}}, 2)
	if _, err := s.store.SaveWithID("session-fixed-graphs", "session-graphs", "test", []GraphArtifact{a, b}, nil); err != nil {
		t.Fatal(err)
	}
	result, err := s.Chat(context.Background(), ChatRequest{Message: "高亮图1和图2的识别码", SessionID: "fixed"})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Highlights[0].Valid || result.Highlights[1].Valid || result.Highlights[1].Error == "" {
		t.Fatal("invalid code must not be highlighted")
	}
	if _, err := s.Chat(context.Background(), ChatRequest{Message: "高亮图99的识别码", SessionID: "fixed"}); err == nil {
		t.Fatal("bad index accepted")
	}
}

func TestGeneratedProgramParses(t *testing.T) {
	source := renderGoSource([]int{1, 2, 3}, []GraphEdge{{Source: 1, Target: 2}, {Source: 2, Target: 3}})
	if _, err := parser.ParseFile(token.NewFileSet(), "main.go", source, parser.AllErrors); err != nil {
		t.Fatal(err)
	}
	highlighted := renderGoSourceHighlighted([]int{1, 2, 3}, []GraphEdge{{Source: 1, Target: 2}}, []int{1, 3}, "#e69320")
	if _, err := parser.ParseFile(token.NewFileSet(), "main.go", highlighted, parser.AllErrors); err != nil {
		t.Fatal(err)
	}
}

func TestConstraintsAndCancellation(t *testing.T) {
	s := testService(t)
	zero, seven := 0, 7
	for _, req := range []GenerateRequest{{Vertices: 8, Count: 1, Connected: true, Edges: &zero}, {Vertices: 1, Count: 2}, {Vertices: 4, Count: 1, TriangleFree: true, Edges: &seven}} {
		if _, err := s.GenerateGraphs(req); err == nil {
			t.Fatalf("impossible request accepted: %+v", req)
		}
	}
	graphs, err := s.GenerateGraphs(GenerateRequest{Vertices: 8, Count: 5, Connected: true, TriangleFree: true, RequireIdentifyingCode: true, Seed: 9})
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range graphs {
		if !g.Connected || !g.IdentifyingCodeValid || countTriangles(8, g.Edges) != 0 {
			t.Fatal("constraint not satisfied")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = s.GenerateGraphsContext(ctx, GenerateRequest{Vertices: 8, Count: 5}); err == nil {
		t.Fatal("cancellation ignored")
	}
}

func TestStoreFailureRollbackAndCopies(t *testing.T) {
	s, _ := NewStore(":memory:")
	input := map[string]any{"key": "before"}
	a, err := s.Save("note", "test", input, nil)
	if err != nil {
		t.Fatal(err)
	}
	input["key"] = "after"
	copy, _ := s.Get(a.ID)
	copy.Content.(map[string]any)["key"] = "changed"
	again, _ := s.Get(a.ID)
	if again.Content.(map[string]any)["key"] != "before" {
		t.Fatal("store exposed mutable map")
	}
	if err := s.SaveBatch([]Artifact{{ID: "valid", Kind: "note", Content: true}, {ID: "invalid", Kind: "", Content: true}}); err == nil {
		t.Fatal("invalid batch accepted")
	}
	if _, ok := s.Get("valid"); ok {
		t.Fatal("partial batch committed")
	}
	if _, err := s.Save("note", "bad", func() {}, nil); err == nil {
		t.Fatal("non JSON content accepted")
	}
}

func TestResponsesModelToolRoundTrip(t *testing.T) {
	var requests int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/responses" {
			t.Errorf("wrong model protocol %s", r.URL.Path)
		}
		var payload map[string]any
		_ = json.NewDecoder(r.Body).Decode(&payload)
		if payload["model"] != "gpt-5.6-sol" {
			t.Error("wrong model")
		}
		requests++
		if requests == 1 {
			fmt.Fprint(w, `{"output":[{"type":"function_call","call_id":"call-0","name":"project_programs","arguments":"{}"}]}`)
		} else if requests == 2 {
			fmt.Fprint(w, `{"output":[{"type":"function_call","call_id":"call-1","name":"generate_graphs","arguments":"{\"vertices\":8,\"count\":5,\"triangle_free\":true}"}]}`)
		} else if requests == 4 {
			fmt.Fprint(w, `{"output":[{"type":"function_call","call_id":"call-2","name":"highlight_graphs","arguments":"{\"graph_indices\":[1,2]}"}]}`)
		} else {
			fmt.Fprint(w, `{"output":[{"type":"message","content":[{"type":"output_text","text":"工具任务已完成。"}]}]}`)
		}
	}))
	defer server.Close()
	s, err := New(Config{StorePath: filepath.Join(t.TempDir(), "model-store.json"), Model: &ModelConfig{URL: server.URL, Model: "gpt-5.6-sol", WireAPI: "responses", Client: &http.Client{Timeout: time.Second * 5}}})
	if err != nil {
		t.Fatal(err)
	}
	first, err := s.Chat(context.Background(), ChatRequest{Message: "生成5个8个顶点且不包含三角形的一般图", Seed: 9})
	if err != nil {
		t.Fatal(err)
	}
	if first.Mode != "model" || len(first.Graphs) != 5 || len(first.Tools) != 2 || first.Tools[0].Name != "project_programs" || first.Tools[1].Name != "generate_graphs" {
		t.Fatal("model output not collected")
	}
	for _, g := range first.Graphs {
		if !g.Connected || g.TriangleCount != 0 {
			t.Fatalf("default graph constraints failed: %+v", g.Edges)
		}
	}
	second, err := s.Chat(context.Background(), ChatRequest{Message: "高亮图1和图2的识别码", SessionID: first.SessionID})
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Highlights) != 2 || !second.Highlights[0].Valid || !second.Highlights[1].Valid || requests != 5 {
		t.Fatalf("model highlight tool failed: %+v", second)
	}
}

func TestChatAndHTTP(t *testing.T) {
	service := testService(t)
	server := httptest.NewServer(service.Handler())
	defer server.Close()
	response, err := http.Post(server.URL+"/api/chat", "application/json", strings.NewReader(`{"message":"生成5个8个顶点且不包含三角形的一般图","seed":9}`))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("unexpected status: %s", response.Status)
	}
	var payload ChatResponse
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Graphs) != 5 || payload.Reply == "" {
		t.Fatalf("unexpected response: %+v", payload)
	}
	if _, err := service.searcher.Search(context.Background(), "graph", 2); err != nil {
		t.Fatal(err)
	}
}

func TestStorePersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "store.json")
	one, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := one.SaveWithID("program-1", "program", "demo", "package main", nil); err != nil {
		t.Fatal(err)
	}
	two, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	artifact, ok := two.Get("program-1")
	if !ok || artifact.Content != "package main" {
		t.Fatalf("artifact was not persisted: %+v", artifact)
	}
	_ = os.Remove(path)
}

func TestAnalyzeUsesOriginalIdentifyingCodeAlgorithms(t *testing.T) {
	service := testService(t)
	result, err := service.AnalyzeGraph(AnalyzeRequest{
		Vertices:  []int{1, 2, 3, 4},
		Edges:     []GraphEdge{{Source: 1, Target: 2}, {Source: 2, Target: 3}, {Source: 3, Target: 4}, {Source: 4, Target: 1}},
		Operation: "all",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Graph.DOT == "" || len(result.MinimumIdentifyingCode) != 3 || len(result.GreedyIdentifyingCode) == 0 {
		t.Fatalf("unexpected analysis response: %+v", result)
	}
	valid, err := service.AnalyzeGraph(AnalyzeRequest{Vertices: []int{1, 2, 3, 4}, Edges: result.Graph.Edges, Code: result.MinimumIdentifyingCode, Operation: "validate_identifying_code"})
	if err != nil || valid.CodeValid == nil || !*valid.CodeValid {
		t.Fatalf("code should validate: %+v, %v", valid, err)
	}
}
