package agent

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type ProjectProgram struct {
	Path      string   `json:"path"`
	Purpose   string   `json:"purpose"`
	Functions []string `json:"functions,omitempty"`
}
type PackageFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}
type ProgramPackageRequest struct {
	Name          string        `json:"name"`
	Reason        string        `json:"reason"`
	OriginalFiles []string      `json:"original_files"`
	ModifiedFiles []PackageFile `json:"modified_files"`
}
type ProgramManifest struct {
	Version         int               `json:"version"`
	Reason          string            `json:"reason"`
	OriginalSHA256  map[string]string `json:"original_sha256"`
	ModifiedFiles   []string          `json:"modified_files"`
	ExecutionStatus string            `json:"execution_status"`
}
type StoredProgramPackage struct {
	Format        string          `json:"format"`
	Manifest      ProgramManifest `json:"manifest"`
	ArchiveBase64 string          `json:"archive_base64"`
}

func projectProgramList() []ProjectProgram {
	return []ProjectProgram{
		{Path: "identifying.go", Purpose: "识别码生成、最小码构造与验证", Functions: []string{"IdentifyingCode", "MinimumIdentifyingCode", "IsIdentifyingCode"}},
		{Path: "graph.go", Purpose: "图构造和 Graph 接口", Functions: []string{"New", "Graph"}},
		{Path: "draw/draw.go", Purpose: "项目现有 DOT 渲染器", Functions: []string{"DOT"}},
		{Path: "traversal.go", Purpose: "图遍历", Functions: []string{"DFS", "BFS"}},
		{Path: "paths.go", Purpose: "路径、连通性和强连通分量", Functions: []string{"ShortestPath", "AllPathsBetween", "StronglyConnectedComponents"}},
		{Path: "dag.go", Purpose: "DAG 分析", Functions: []string{"TopologicalSort", "TransitiveReduction"}},
		{Path: "trees.go", Purpose: "生成树算法", Functions: []string{"MinimumSpanningTree", "MaximumSpanningTree"}},
		{Path: "go.mod", Purpose: "复制代码所需模块声明"},
		{Path: "LICENSE", Purpose: "复制代码所需 Apache-2.0 许可"},
	}
}

func findProjectRoot(configured string) string {
	if configured != "" {
		root, err := filepath.Abs(configured)
		if err == nil {
			return root
		}
		return ""
	}
	root, err := os.Getwd()
	if err != nil {
		return ""
	}
	for i := 0; i < 12; i++ {
		data, err := os.ReadFile(filepath.Join(root, "go.mod"))
		if err == nil && strings.Contains(string(data), "module github.com/dominikbraun/graph") {
			return root
		}
		parent := filepath.Dir(root)
		if parent == root {
			break
		}
		root = parent
	}
	return ""
}

func (s *Service) ProjectSource(name string) (string, error) {
	allowed := false
	for _, p := range projectProgramList() {
		if p.Path == name {
			allowed = true
			break
		}
	}
	if !allowed {
		return "", fmt.Errorf("project source path is not allowlisted")
	}
	if s.projectDir == "" {
		return "", fmt.Errorf("project source is unavailable; set Config.ProjectDir")
	}
	target := s.projectDir
	root, err := os.Lstat(target)
	if err != nil {
		return "", err
	}
	if !root.IsDir() || root.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("project root must be a real directory")
	}
	for _, part := range strings.Split(name, "/") {
		target = filepath.Join(target, part)
		info, err := os.Lstat(target)
		if err != nil {
			return "", err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("project source symlinks are not allowed")
		}
	}
	info, err := os.Stat(target)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() > 512<<10 {
		return "", fmt.Errorf("project source is invalid or too large")
	}
	data, err := os.ReadFile(target)
	return string(data), err
}

func (s *Service) PackageProgram(req ProgramPackageRequest) (Artifact, error) {
	if strings.TrimSpace(req.Name) == "" || strings.TrimSpace(req.Reason) == "" || len(req.OriginalFiles) == 0 || len(req.ModifiedFiles) == 0 {
		return Artifact{}, fmt.Errorf("name, reason, original_files, and modified_files are required")
	}
	if len(req.OriginalFiles) > 20 || len(req.ModifiedFiles) > 20 {
		return Artifact{}, fmt.Errorf("too many package files")
	}
	files := map[string]string{}
	manifest := ProgramManifest{Version: 1, Reason: req.Reason, OriginalSHA256: map[string]string{}, ModifiedFiles: []string{}, ExecutionStatus: "not-executed"}
	for _, name := range req.OriginalFiles {
		source, err := s.ProjectSource(name)
		if err != nil {
			return Artifact{}, err
		}
		if _, duplicate := files[name]; duplicate {
			return Artifact{}, fmt.Errorf("duplicate source %q", name)
		}
		files[name] = source
		digest := sha256.Sum256([]byte(source))
		manifest.OriginalSHA256[name] = fmt.Sprintf("%x", digest)
	}
	total := 0
	seen := map[string]bool{}
	for _, file := range req.ModifiedFiles {
		if !safePackagePath(file.Path) || strings.EqualFold(file.Path, "manifest.json") || strings.EqualFold(file.Path, "go.mod") || strings.EqualFold(file.Path, "LICENSE") {
			return Artifact{}, fmt.Errorf("invalid or reserved package path %q", file.Path)
		}
		key := strings.ToLower(file.Path)
		if seen[key] {
			return Artifact{}, fmt.Errorf("duplicate package path %q", file.Path)
		}
		seen[key] = true
		total += len(file.Content)
		if strings.TrimSpace(file.Content) == "" || total > 1<<20 {
			return Artifact{}, fmt.Errorf("modified files must be nonempty and total at most 1 MiB")
		}
		files[file.Path] = file.Content
		manifest.ModifiedFiles = append(manifest.ModifiedFiles, file.Path)
	}
	for name, source := range files {
		total += len(source)
		if total > 2<<20 {
			return Artifact{}, fmt.Errorf("package source exceeds 2 MiB")
		}
		_ = name
	}
	manifestBytes, _ := json.MarshalIndent(manifest, "", "  ")
	files["manifest.json"] = string(manifestBytes)
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sortStrings(names)
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for _, name := range names {
		entry, err := writer.Create(name)
		if err != nil {
			return Artifact{}, err
		}
		if _, err = entry.Write([]byte(files[name])); err != nil {
			return Artifact{}, err
		}
	}
	if err := writer.Close(); err != nil {
		return Artifact{}, err
	}
	pkg := StoredProgramPackage{Format: "zip+base64", Manifest: manifest, ArchiveBase64: base64.StdEncoding.EncodeToString(buffer.Bytes())}
	return s.store.Save("program", req.Name, pkg, map[string]string{"format": "zip", "execution_status": "not-executed", "origin": "copied-project-program"})
}

func safePackagePath(name string) bool {
	if name == "" || len(name) > 180 || strings.ContainsAny(name, "\\:\x00<>\"|?*\r\n\t") || strings.HasPrefix(name, "/") || filepath.IsAbs(name) || filepath.Clean(filepath.FromSlash(name)) != filepath.FromSlash(name) {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if part == "" || part == ".." || strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") {
			return false
		}
		stem := strings.ToUpper(strings.SplitN(part, ".", 2)[0])
		if stem == "CON" || stem == "PRN" || stem == "AUX" || stem == "NUL" {
			return false
		}
	}
	return true
}

func sortStrings(values []string) {
	for i := 1; i < len(values); i++ {
		for j := i; j > 0 && values[j] < values[j-1]; j-- {
			values[j], values[j-1] = values[j-1], values[j]
		}
	}
}
