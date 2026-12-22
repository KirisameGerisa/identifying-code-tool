package agent

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBehaviorRulesAndDefaultConnectivity(t *testing.T) {
	if !strings.Contains(behaviorRules, "默认生成连通图") || !strings.Contains(behaviorRules, "优先复用项目算法") || !strings.Contains(behaviorRules, "只有无法通过复制修改满足时，才自行新写算法") {
		t.Fatal("required behavior rules are not embedded")
	}
	s := testService(t)
	graphs, err := s.GenerateGraphs(GenerateRequest{Vertices: 8, Count: 5, TriangleFree: true, Seed: 12})
	if err != nil {
		t.Fatal(err)
	}
	for _, graph := range graphs {
		if !graph.Connected || graph.TriangleCount != 0 {
			t.Fatalf("default simulation graph is invalid: %+v", graph)
		}
	}
	nonconnected, err := s.GenerateGraphs(GenerateRequest{Vertices: 8, Count: 1, TriangleFree: true, AllowDisconnected: true, Edges: intPtr(0), Seed: 12})
	if err != nil {
		t.Fatal(err)
	}
	for _, graph := range nonconnected {
		if graph.Connected {
			t.Fatal("explicitly allowed nonconnected graph was forced connected")
		}
	}
}

func intPtr(value int) *int { return &value }

func TestExistingProgramCopyPackageDoesNotModifyOriginal(t *testing.T) {
	s := testService(t)
	before, err := s.ProjectSource("identifying.go")
	if err != nil {
		t.Fatal(err)
	}
	request := ProgramPackageRequest{
		Name:          "adapted-identifying-code",
		Reason:        "The existing output format cannot include a requested custom JSON report.",
		OriginalFiles: []string{"identifying.go", "go.mod", "LICENSE"},
		ModifiedFiles: []PackageFile{{Path: "cmd/main.go", Content: "package main\nfunc main() {}\n"}},
	}
	artifact, err := s.PackageProgram(request)
	if err != nil {
		t.Fatal(err)
	}
	after, err := s.ProjectSource("identifying.go")
	if err != nil || before != after {
		t.Fatal("copy/adapt workflow changed the original project algorithm")
	}
	if artifact.Metadata["execution_status"] != "not-executed" {
		t.Fatal("stored program package must be marked not-executed")
	}
	raw, _ := json.Marshal(artifact.Content)
	var pkg StoredProgramPackage
	if err := json.Unmarshal(raw, &pkg); err != nil {
		t.Fatal(err)
	}
	archive, err := base64.StdEncoding.DecodeString(pkg.ArchiveBase64)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		t.Fatal(err)
	}
	foundManifest, foundOriginal, foundModified := false, false, false
	for _, file := range reader.File {
		switch file.Name {
		case "manifest.json":
			foundManifest = true
		case "identifying.go":
			foundOriginal = true
		case "cmd/main.go":
			foundModified = true
		}
	}
	if !foundManifest || !foundOriginal || !foundModified {
		t.Fatalf("incomplete package: manifest=%v original=%v modified=%v", foundManifest, foundOriginal, foundModified)
	}
	server := httptest.NewServer(s.Handler())
	defer server.Close()
	response, err := http.Get(server.URL + "/api/store/" + artifact.ID + "/download")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	downloaded, _ := io.ReadAll(response.Body)
	if response.StatusCode != http.StatusOK || !bytes.Equal(downloaded, archive) {
		t.Fatal("stored program package download mismatch")
	}
	for _, path := range []string{"../identifying.go", ".env", "agent/model.go", "C:/secret"} {
		if _, err := s.ProjectSource(path); err == nil {
			t.Fatalf("source path should not be exposed: %s", path)
		}
	}
	request.ModifiedFiles[0].Path = "../escape.go"
	if _, err := s.PackageProgram(request); err == nil {
		t.Fatal("unsafe package path accepted")
	}
}

func TestProjectToolsCanBeCalledBeforeGeneration(t *testing.T) {
	s := testService(t)
	call := modelToolCall{Type: "function"}
	call.Function.Name = "project_programs"
	call.Function.Arguments = "{}"
	result, trace, err := s.executeModelTool(context.Background(), call)
	if err != nil || trace.Status != "ok" || len(result.(map[string]any)["programs"].([]ProjectProgram)) == 0 {
		t.Fatalf("project program list failed: %v", err)
	}
	call.Function.Name = "read_project_program"
	call.Function.Arguments = `{"path":"identifying.go"}`
	result, trace, err = s.executeModelTool(context.Background(), call)
	if err != nil || trace.Status != "ok" || !strings.Contains(result.(map[string]any)["source"].(string), "func MinimumIdentifyingCode") {
		t.Fatalf("project source read failed: %v", err)
	}
}
