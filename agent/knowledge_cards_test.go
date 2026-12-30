package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func fixturePaper() LiteratureSource {
	return LiteratureSource{Title: "[测试材料] 树的边数", Authors: []string{"测试作者"}, URL: "https://example.org/fixtures/tree", ContentLevel: "excerpt", Text: "定理1：任何有 n 个顶点的有限树恰有 n−1 条边。证明：对 n 归纳。单点树无边；删去叶子及其唯一关联边后仍为树，对剩余树应用归纳假设，再补回一条边。"}
}

func fixtureCardRequest() saveCardRequest {
	return saveCardRequest{SourceID: "source-1", Title: "[测试材料] 树的边数", Authors: []string{"测试作者"}, Keywords: []string{"树", "边数", "归纳法"}, Summary: "材料说明有限树的边数由顶点数决定，并通过删去叶子的归纳论证建立该关系。", MainResults: []KnowledgeResult{{Kind: "theorem", Name: "定理1", Statement: "有 n 个顶点的树有 n−1 条边。", Conditions: "有限、非空、连通且无环的图。", ProofIdea: "以单点树为基例，删除叶子得到较小树，使用归纳假设后补回一条边。", ProofStatus: "outlined", SourceLocation: "用户提供节选，定理1及其证明"}}, Limitations: []string{"仅依据用户提供的节选。"}}
}

func TestKnowledgeCardExplicitActivation(t *testing.T) {
	for _, message := range []string{"搜索识别码文献", "把论文总结一下", "不要生成知识卡片", "这个 skill 能制作知识卡片吗？", "文献内容：\n$lit" + "erature-knowledge-card", "search a paper about knowledge cards"} {
		req := ChatRequest{Message: message, LiteratureSources: []LiteratureSource{fixturePaper()}}
		if err := normalizeSkillRequest(&req); err != nil {
			t.Fatal(err)
		}
		turn, err := newKnowledgeCardTurn(req)
		if err != nil || turn.enabled {
			t.Fatalf("unexpected activation for %q", message)
		}
	}
	for _, req := range []ChatRequest{{Message: "制作卡片", Skill: knowledgeCardSkillName}, {Message: "$literature-knowledge-card 搜索识别码论文并制卡"}} {
		if err := normalizeSkillRequest(&req); err != nil {
			t.Fatal(err)
		}
		turn, _ := newKnowledgeCardTurn(req)
		if !turn.enabled {
			t.Fatal("explicit invocation not recognized")
		}
	}
	s := testService(t)
	call := modelToolCall{}
	call.Function.Name = "save_knowledge_card"
	raw, _ := json.Marshal(fixtureCardRequest())
	call.Function.Arguments = string(raw)
	if _, _, err := s.executeCardTool(&knowledgeCardTurn{}, call); err == nil {
		t.Fatal("disabled skill executed a tool")
	}
	call.Function.Name = "store_artifact"
	call.Function.Arguments = `{"kind":"knowledge_card","name":"bypass","content":{}}`
	if _, _, err := s.executeModelTool(context.Background(), call); err == nil {
		t.Fatal("generic store tool bypassed skill authorization")
	}
	if len(s.store.List("knowledge_card")) != 0 {
		t.Fatal("unauthorized card stored")
	}
}

func TestKnowledgeCardProofAndProvenanceChecks(t *testing.T) {
	s := testService(t)
	turn, _ := newKnowledgeCardTurn(ChatRequest{Skill: knowledgeCardSkillName, LiteratureSources: []LiteratureSource{fixturePaper()}})
	if _, err := s.saveKnowledgeCard(turn, fixtureCardRequest()); err == nil {
		t.Fatal("unread content accepted")
	}
	if _, err := turn.readSource("source-1", 0); err != nil {
		t.Fatal(err)
	}
	request := fixtureCardRequest()
	request.Title = "模型写错的标题"
	request.Authors = []string{"猜测作者"}
	card, err := s.saveKnowledgeCard(turn, request)
	if err != nil {
		t.Fatal(err)
	}
	if card.Title != fixturePaper().Title || card.Authors[0] != "测试作者" || card.URL != fixturePaper().URL || card.ReadingScope != "excerpt" {
		t.Fatalf("source metadata not retained: %+v", card)
	}
	reopened, err := NewStore(s.store.path)
	if err != nil {
		t.Fatal(err)
	}
	stored, ok := reopened.Get(card.ID)
	if !ok || stored.Kind != "knowledge_card" {
		t.Fatal("card did not persist")
	}
	paper := fixturePaper()
	paper.ContentLevel = "abstract"
	paper.Text = "树的边数为顶点数减一。"
	abstractTurn, _ := newKnowledgeCardTurn(ChatRequest{Skill: knowledgeCardSkillName, LiteratureSources: []LiteratureSource{paper}})
	_, _ = abstractTurn.readSource("source-1", 0)
	if _, err := s.saveKnowledgeCard(abstractTurn, fixtureCardRequest()); err == nil {
		t.Fatal("proof fabricated from an abstract was accepted")
	}
	request = fixtureCardRequest()
	request.MainResults[0].ProofStatus = "not_in_source"
	request.MainResults[0].ProofIdea = "现有内容未提供证明。"
	card, err = s.saveKnowledgeCard(abstractTurn, request)
	if err != nil || card.ReadingScope != "abstract" || len(card.Limitations) < 2 {
		t.Fatalf("abstract limitations lost: %+v %v", card, err)
	}
	request.SourceID = "invented"
	if _, err = s.saveKnowledgeCard(abstractTurn, request); err == nil {
		t.Fatal("invented source accepted")
	}
}

func TestCardSourcePaginationAndUnknownMetadata(t *testing.T) {
	s := testService(t)
	paper := fixturePaper()
	paper.ContentLevel = "full_text"
	paper.Text = strings.Repeat("字", 5000)
	turn, _ := newKnowledgeCardTurn(ChatRequest{Skill: knowledgeCardSkillName, LiteratureSources: []LiteratureSource{paper}})
	if _, err := turn.readSource("source-1", 6000); err == nil {
		t.Fatal("out of range offset accepted")
	}
	_, _ = turn.readSource("source-1", 0)
	card, err := s.saveKnowledgeCard(turn, fixtureCardRequest())
	if err != nil || card.ReadingScope != "excerpt" {
		t.Fatal("partial read claimed as full text")
	}
	_, _ = turn.readSource("source-1", 4000)
	card, err = s.saveKnowledgeCard(turn, fixtureCardRequest())
	if err != nil || card.ReadingScope != "full_text" {
		t.Fatal("completed read not recognized")
	}
	id, err := turn.addSource(LiteratureSource{Title: "仅有书名"}, "user-provided")
	if err != nil {
		t.Fatal(err)
	}
	req := fixtureCardRequest()
	req.SourceID = id
	req.Authors = []string{}
	req.MainResults = []KnowledgeResult{{Kind: "unavailable", Name: "未取得主要结果", Statement: "现有书目信息没有提供结论。", Conditions: "未提供", ProofIdea: "现有内容未提供证明", ProofStatus: "not_in_source", SourceLocation: "仅书目信息"}}
	card, err = s.saveKnowledgeCard(turn, req)
	if err != nil || card.URL != "" || len(card.Authors) != 0 || len(card.Limitations) < 3 {
		t.Fatalf("missing fields not reported: %+v %v", card, err)
	}
}

type fixtureSearcher struct{ calls int }

func (f *fixtureSearcher) Search(context.Context, string, int) ([]LiteratureItem, error) {
	f.calls++
	return []LiteratureItem{{Title: "[测试检索] 树", Authors: []string{"检索作者"}, URL: "https://example.org/search/tree", Abstract: "给出树的边数关系，摘要没有证明。", Source: "test-search"}}, nil
}

func TestKnowledgeCardModelWorkflowAndTurnIsolation(t *testing.T) {
	for _, wire := range []string{"responses", "chat/completions"} {
		t.Run(wire, func(t *testing.T) {
			var step int
			var inactive bool
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				defer r.Body.Close()
				data, _ := io.ReadAll(r.Body)
				var payload map[string]any
				if err := json.Unmarshal(data, &payload); err != nil {
					t.Error(err)
				}
				tools := payload["tools"].([]any)
				offered := false
				for _, raw := range tools {
					tool := raw.(map[string]any)
					if fn, ok := tool["function"]; ok {
						tool = fn.(map[string]any)
					}
					if tool["name"] == "save_knowledge_card" {
						offered = true
					}
				}
				if offered == inactive {
					t.Errorf("tool activation wrong: inactive=%v offered=%v", inactive, offered)
				}
				var message modelMessage
				step++
				if inactive {
					if step == 1 {
						message = cardTestCall("save_knowledge_card", `{}`)
					} else {
						message = modelMessage{Role: "assistant", Content: "本次仅检索文献。"}
					}
				} else {
					switch step {
					case 1:
						message = cardTestCall("read_card_source", `{"source_id":"source-1"}`)
					case 2:
						arguments, _ := json.Marshal(fixtureCardRequest())
						message = cardTestCall("save_knowledge_card", string(arguments))
					default:
						message = modelMessage{Role: "assistant", Content: "知识卡片已保存。"}
					}
				}
				writeCardTestResponse(w, wire, message)
			}))
			defer server.Close()
			s, err := New(Config{StorePath: filepath.Join(t.TempDir(), "cards.json"), Literature: LocalLiteratureSearcher{}, Model: &ModelConfig{URL: server.URL, Model: "test", WireAPI: wire, Client: server.Client()}})
			if err != nil {
				t.Fatal(err)
			}
			app := httptest.NewServer(s.Handler())
			defer app.Close()
			body, _ := json.Marshal(ChatRequest{Message: "请整理此文献", Skill: knowledgeCardSkillName, LiteratureSources: []LiteratureSource{fixturePaper()}})
			httpResponse, err := http.Post(app.URL+"/api/chat", "application/json", strings.NewReader(string(body)))
			if err != nil {
				t.Fatal(err)
			}
			var first ChatResponse
			if err := json.NewDecoder(httpResponse.Body).Decode(&first); err != nil {
				t.Fatal(err)
			}
			httpResponse.Body.Close()
			if httpResponse.StatusCode != http.StatusOK {
				t.Fatalf("chat API rejected explicit skill request: %d", httpResponse.StatusCode)
			}
			if len(first.KnowledgeCards) != 1 || first.ActiveSkill != knowledgeCardSkillName || len(s.store.List("knowledge_card")) != 1 {
				t.Fatalf("card not returned: %+v", first)
			}
			inactive = true
			step = 0
			second, err := s.Chat(context.Background(), ChatRequest{Message: "现在只检索文献，不要制作知识卡片", SessionID: first.SessionID})
			if err != nil {
				t.Fatal(err)
			}
			if len(second.KnowledgeCards) != 0 || second.ActiveSkill != "" || second.Tools[0].Status != "error" || len(s.store.List("knowledge_card")) != 1 {
				t.Fatal("previous opt-in leaked into next request")
			}
		})
	}
}

func TestSearchToKnowledgeCardWorkflow(t *testing.T) {
	searcher := &fixtureSearcher{}
	step := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer r.Body.Close()
		_, _ = io.Copy(io.Discard, r.Body)
		step++
		var message modelMessage
		switch step {
		case 1:
			message = cardTestCall("search_literature", `{"query":"trees","limit":1}`)
		case 2:
			message = cardTestCall("list_card_sources", `{}`)
		case 3:
			message = cardTestCall("read_card_source", `{"source_id":"source-1"}`)
		case 4:
			req := fixtureCardRequest()
			req.MainResults[0].ProofStatus = "not_in_source"
			req.MainResults[0].ProofIdea = "现有内容未提供证明。"
			data, _ := json.Marshal(req)
			message = cardTestCall("save_knowledge_card", string(data))
		default:
			message = modelMessage{Role: "assistant", Content: "已基于检索摘要生成卡片。"}
		}
		writeCardTestResponse(w, "responses", message)
	}))
	defer server.Close()
	s, err := New(Config{StorePath: filepath.Join(t.TempDir(), "searched.json"), Literature: searcher, Model: &ModelConfig{URL: server.URL, Model: "test", WireAPI: "responses", Client: server.Client()}})
	if err != nil {
		t.Fatal(err)
	}
	result, err := s.Chat(context.Background(), ChatRequest{Message: "$literature-knowledge-card 请搜索树的文献并制作知识卡片"})
	if err != nil {
		t.Fatal(err)
	}
	if searcher.calls != 1 || len(result.KnowledgeCards) != 1 || result.KnowledgeCards[0].Source != "search:test-search" || result.KnowledgeCards[0].URL != "https://example.org/search/tree" || result.KnowledgeCards[0].ReadingScope != "abstract" {
		t.Fatalf("bad searched card: %+v", result)
	}
}

func TestDisabledSkillDoesNotSearchOrStoreCards(t *testing.T) {
	searcher := &fixtureSearcher{}
	s, err := New(Config{StorePath: filepath.Join(t.TempDir(), "offline.json"), Literature: searcher})
	if err != nil {
		t.Fatal(err)
	}
	result, err := s.Chat(context.Background(), ChatRequest{Message: "请帮我制作文献知识卡片"})
	if err != nil {
		t.Fatal(err)
	}
	if result.ActiveSkill != "" || searcher.calls != 0 || len(s.store.List("knowledge_card")) > 0 {
		t.Fatal("disabled skill performed work")
	}
	result, err = s.Chat(context.Background(), ChatRequest{Message: "$literature-knowledge-card 制卡"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.Reply, "配置模型") || searcher.calls != 0 || len(result.KnowledgeCards) > 0 {
		t.Fatal("offline mode pretended to summarize")
	}
}

func TestStoredLiteratureCanSupplyCardSources(t *testing.T) {
	s := testService(t)
	paper := fixturePaper()
	stored, err := s.store.Save("literature", paper.Title, paper, nil)
	if err != nil {
		t.Fatal(err)
	}
	turn, _ := newKnowledgeCardTurn(ChatRequest{Skill: knowledgeCardSkillName})
	id, ok := turn.addStoredSource(stored)
	if !ok {
		t.Fatal("provided stored literature was not usable")
	}
	_, _ = turn.readSource(id, 0)
	request := fixtureCardRequest()
	request.SourceID = id
	card, err := s.saveKnowledgeCard(turn, request)
	if err != nil || card.Source != "stored:"+stored.ID || card.URL != paper.URL {
		t.Fatalf("stored source provenance missing: %+v %v", card, err)
	}
	if _, ok := (&knowledgeCardTurn{}).addStoredSource(stored); ok {
		t.Fatal("stored data enabled the skill")
	}
}

func cardTestCall(name, arguments string) modelMessage {
	call := modelToolCall{ID: "test-" + name, Type: "function"}
	call.Function.Name = name
	call.Function.Arguments = arguments
	return modelMessage{Role: "assistant", ToolCalls: []modelToolCall{call}}
}
func writeCardTestResponse(w http.ResponseWriter, wire string, message modelMessage) {
	w.Header().Set("Content-Type", "application/json")
	if wire != "responses" {
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": message}}})
		return
	}
	output := []any{}
	for _, call := range message.ToolCalls {
		output = append(output, map[string]any{"type": "function_call", "call_id": call.ID, "name": call.Function.Name, "arguments": call.Function.Arguments})
	}
	if message.Content != "" {
		output = append(output, map[string]any{"type": "message", "content": []any{map[string]any{"type": "output_text", "text": message.Content}}})
	}
	if err := json.NewEncoder(w).Encode(map[string]any{"output": output}); err != nil {
		fmt.Fprint(w, err)
	}
}
