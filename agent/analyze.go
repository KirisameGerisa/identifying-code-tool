package agent

import (
	"bytes"
	"fmt"
	"sort"
	"time"

	graphlib "github.com/dominikbraun/graph"
	"github.com/dominikbraun/graph/draw"
)

type AnalyzeRequest struct {
	Vertices  []int       `json:"vertices"`
	Edges     []GraphEdge `json:"edges"`
	Code      []int       `json:"code,omitempty"`
	Operation string      `json:"operation,omitempty"`
	Store     bool        `json:"store"`
}

type AnalyzeResponse struct {
	Graph                  GraphArtifact `json:"graph"`
	MinimumIdentifyingCode []int         `json:"minimum_identifying_code,omitempty"`
	GreedyIdentifyingCode  []int         `json:"greedy_identifying_code,omitempty"`
	CodeValid              *bool         `json:"code_valid,omitempty"`
	Operation              string        `json:"operation"`
}

func (s *Service) AnalyzeGraph(req AnalyzeRequest) (AnalyzeResponse, error) {
	if len(req.Vertices) < 1 || len(req.Vertices) > s.maxVertices {
		return AnalyzeResponse{}, fmt.Errorf("vertices must contain 1–%d items", s.maxVertices)
	}
	operation := req.Operation
	if operation == "" {
		operation = "all"
	}
	switch operation {
	case "all", "minimum_identifying_code", "identifying_code", "validate_identifying_code", "statistics":
	default:
		return AnalyzeResponse{}, fmt.Errorf("unknown operation %q", operation)
	}
	if operation == "minimum_identifying_code" && len(req.Vertices) > 12 {
		return AnalyzeResponse{}, fmt.Errorf("HTTP 精确最小识别码限 12 个顶点；较大图可使用 identifying_code")
	}
	seen := map[int]bool{}
	for _, v := range req.Vertices {
		if v < 1 || seen[v] {
			return AnalyzeResponse{}, fmt.Errorf("vertices must be unique positive integers")
		}
		seen[v] = true
	}
	g := graphlib.New(graphlib.IntHash)
	for _, v := range req.Vertices {
		if err := g.AddVertex(v); err != nil {
			return AnalyzeResponse{}, err
		}
	}
	for _, e := range req.Edges {
		if e.Weight != nil {
			return AnalyzeResponse{}, fmt.Errorf("该识别码接口只接受无权图，原库加权图 API 保持可用")
		}
		if e.Source == e.Target || !seen[e.Source] || !seen[e.Target] {
			return AnalyzeResponse{}, fmt.Errorf("edge %d-%d references an invalid vertex", e.Source, e.Target)
		}
		if err := g.AddEdge(e.Source, e.Target); err != nil {
			return AnalyzeResponse{}, err
		}
	}
	var dot bytes.Buffer
	if err := draw.DOT(g, &dot); err != nil {
		return AnalyzeResponse{}, err
	}
	stats := graphStats(adjacencyForVertices(req.Vertices, normalizeEdges(req.Edges)))
	vertices := append([]int(nil), req.Vertices...)
	sort.Ints(vertices)
	edges := normalizeEdges(req.Edges)
	artifact := GraphArtifact{ID: graphID(vertices, edges), Index: 1, Vertices: vertices, Edges: edges, DOT: dot.String(), SVG: renderSVG(vertices, edges), GoSource: renderGoSource(vertices, edges), TriangleCount: stats.triangles, Connected: stats.components == 1, Bipartite: stats.bipartite, Components: stats.components, DegreeSequence: stats.degrees, DistinctnessMethod: "not-applicable"}
	result := AnalyzeResponse{Graph: artifact, Operation: operation}
	artifact.GeneratedAt = time.Now().UTC()
	if operation == "minimum_identifying_code" || (operation == "all" && len(vertices) <= 12) {
		code, err := graphlib.MinimumIdentifyingCode(g)
		if err != nil {
			artifact.IdentifyingCodeError = err.Error()
		} else {
			sort.Ints(code)
			result.MinimumIdentifyingCode = code
			artifact.IdentifyingCode = code
			artifact.IdentifyingCodeMethod = "exact-minimum"
			artifact.IdentifyingCodeValid = true
		}
	}
	if operation == "identifying_code" || operation == "all" {
		code, err := graphlib.IdentifyingCode(g)
		if err != nil {
			artifact.IdentifyingCodeError = err.Error()
		} else {
			sort.Ints(code)
			result.GreedyIdentifyingCode = code
			if artifact.IdentifyingCodeMethod == "" {
				artifact.IdentifyingCode = code
				artifact.IdentifyingCodeMethod = "greedy"
			}
			valid, validErr := graphlib.IsIdentifyingCode(g, code)
			artifact.IdentifyingCodeValid = valid
			if validErr != nil {
				artifact.IdentifyingCodeError = validErr.Error()
			}
		}
	}
	if operation == "validate_identifying_code" {
		valid, err := graphlib.IsIdentifyingCode(g, req.Code)
		if err != nil {
			return AnalyzeResponse{}, err
		}
		result.CodeValid = &valid
		artifact.IdentifyingCode = req.Code
		artifact.IdentifyingCodeValid = valid
		artifact.IdentifyingCodeMethod = "provided"
	}
	result.Graph = artifact
	if req.Store {
		stored, err := s.store.SaveWithID(artifact.ID, "graph", "analyzed", artifact, nil)
		if err != nil {
			return AnalyzeResponse{}, err
		}
		result.Graph.ID = stored.ID
	}
	return result, nil
}

func normalizeEdges(edges []GraphEdge) []GraphEdge {
	result := append([]GraphEdge(nil), edges...)
	for i := range result {
		if result[i].Source > result[i].Target {
			result[i].Source, result[i].Target = result[i].Target, result[i].Source
		}
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Source != result[j].Source {
			return result[i].Source < result[j].Source
		}
		return result[i].Target < result[j].Target
	})
	return result
}

func adjacencyForVertices(vertices []int, edges []GraphEdge) [][]bool {
	indices := make(map[int]int, len(vertices))
	for i, v := range vertices {
		indices[v] = i
	}
	adj := make([][]bool, len(vertices))
	for i := range adj {
		adj[i] = make([]bool, len(vertices))
	}
	for _, e := range edges {
		a, b := indices[e.Source], indices[e.Target]
		adj[a][b] = true
		adj[b][a] = true
	}
	return adj
}
