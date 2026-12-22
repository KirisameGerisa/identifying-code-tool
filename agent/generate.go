package agent

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"go/format"
	"math"
	"math/rand"
	"sort"
	"time"

	graphlib "github.com/dominikbraun/graph"
	"github.com/dominikbraun/graph/draw"
)

// GenerateRequest describes simple undirected graphs. Every returned graph is
// checked against these constraints, and every pair is proven non-isomorphic.
type GenerateRequest struct {
	SessionID              string `json:"session_id,omitempty"`
	Vertices               int    `json:"vertices"`
	Count                  int    `json:"count"`
	TriangleFree           bool   `json:"triangle_free"`
	Connected              bool   `json:"connected"`
	AllowDisconnected      bool   `json:"allow_disconnected,omitempty"`
	Bipartite              bool   `json:"bipartite"`
	Acyclic                bool   `json:"acyclic"`
	Edges                  *int   `json:"edges,omitempty"`
	MinEdges               int    `json:"min_edges,omitempty"`
	MaxEdges               *int   `json:"max_edges,omitempty"`
	RequireIdentifyingCode bool   `json:"require_identifying_code"`
	Seed                   int64  `json:"seed,omitempty"`
	Store                  bool   `json:"store"`
}

type GraphEdge struct {
	Source int  `json:"source"`
	Target int  `json:"target"`
	Weight *int `json:"weight,omitempty"`
}

type GraphArtifact struct {
	ID                    string      `json:"id"`
	Index                 int         `json:"index"`
	Vertices              []int       `json:"vertices"`
	Edges                 []GraphEdge `json:"edges"`
	DOT                   string      `json:"dot"`
	SVG                   string      `json:"svg"`
	GoSource              string      `json:"go_source"`
	TriangleCount         int         `json:"triangle_count"`
	Connected             bool        `json:"connected"`
	Bipartite             bool        `json:"bipartite"`
	Components            int         `json:"components"`
	DegreeSequence        []int       `json:"degree_sequence"`
	IdentifyingCode       []int       `json:"identifying_code,omitempty"`
	IdentifyingCodeValid  bool        `json:"identifying_code_valid"`
	IdentifyingCodeMethod string      `json:"identifying_code_method"`
	IdentifyingCodeError  string      `json:"identifying_code_error,omitempty"`
	DistinctnessMethod    string      `json:"distinctness_method"`
	HighlightVertices     []int       `json:"highlight_vertices,omitempty"`
	HighlightColor        string      `json:"highlight_color,omitempty"`
	Seed                  int64       `json:"seed"`
	GeneratedAt           time.Time   `json:"generated_at"`
}

func (s *Service) GenerateGraphs(req GenerateRequest) ([]GraphArtifact, error) {
	return s.GenerateGraphsContext(context.Background(), req)
}

func (s *Service) GenerateGraphsContext(parent context.Context, req GenerateRequest) ([]GraphArtifact, error) {
	// Connected graphs are the default. Nonconnected results are considered
	// only when the caller explicitly opts in with allow_disconnected.
	if !req.AllowDisconnected {
		req.Connected = true
	}
	ctx, cancel := context.WithTimeout(parent, 15*time.Second)
	defer cancel()
	if req.Vertices < 1 || req.Vertices > s.maxVertices || req.Count < 1 || req.Count > s.maxGraphs {
		return nil, fmt.Errorf("顶点数须为 1–%d，图数量须为 1–%d", s.maxVertices, s.maxGraphs)
	}
	minEdges, maxEdges, err := edgeBounds(req)
	if err != nil {
		return nil, err
	}
	if req.Seed == 0 {
		req.Seed = time.Now().UnixNano()
	}
	rng := rand.New(rand.NewSource(req.Seed))
	results := make([]GraphArtifact, 0, req.Count)
	accepted := make([][][]bool, 0, req.Count)
	for attempt := 0; attempt < 4000 && len(results) < req.Count; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("生成超时或取消，已找到 %d/%d 张；请放宽条件：%w", len(results), req.Count, err)
		}
		edges := candidateEdges(req, minEdges+rng.Intn(maxEdges-minEdges+1), rng)
		adj := adjacency(req.Vertices, edges)
		stats := graphStats(adj)
		if len(edges) < minEdges || len(edges) > maxEdges || (req.Connected && stats.components != 1) || (req.TriangleFree && stats.triangles != 0) || (req.Bipartite && !stats.bipartite) || (req.Acyclic && len(edges) != req.Vertices-stats.components) {
			continue
		}
		duplicate := false
		for _, old := range accepted {
			same, decided := isomorphic(ctx, old, adj)
			// An exhausted comparison never counts as evidence of distinctness.
			if same || !decided {
				duplicate = true
				break
			}
		}
		if duplicate {
			continue
		}
		artifact, err := buildGraphArtifact(req.Vertices, edges, len(results)+1)
		if err != nil {
			return nil, err
		}
		if req.RequireIdentifyingCode && !artifact.IdentifyingCodeValid {
			continue
		}
		artifact.Seed = req.Seed
		results = append(results, artifact)
		accepted = append(accepted, adj)
	}
	if len(results) != req.Count {
		return nil, fmt.Errorf("在搜索预算内仅找到 %d/%d 个非同构图；未保存部分结果。这不证明其余图不存在，请放宽条件或更换 seed", len(results), req.Count)
	}
	if req.Store {
		items := make([]Artifact, len(results))
		for i, result := range results {
			items[i] = Artifact{ID: result.ID, Kind: "graph", Name: fmt.Sprintf("%d 顶点图 %d", req.Vertices, i+1), Content: result}
		}
		if err := s.store.SaveBatch(items); err != nil {
			return nil, err
		}
	}
	return results, nil
}

func edgeBounds(req GenerateRequest) (int, int, error) {
	n := req.Vertices
	upper := n * (n - 1) / 2
	if req.TriangleFree || req.Bipartite {
		upper = n * n / 4
	}
	if req.Acyclic && upper > n-1 {
		upper = n - 1
	}
	lo, hi := req.MinEdges, upper
	if req.MaxEdges != nil {
		hi = *req.MaxEdges
	}
	if req.Edges != nil {
		lo, hi = *req.Edges, *req.Edges
	}
	if req.MinEdges < 0 || (req.MaxEdges != nil && *req.MaxEdges < 0) || (req.Edges != nil && *req.Edges < 0) {
		return 0, 0, fmt.Errorf("边数不能为负数")
	}
	if req.Edges != nil && (*req.Edges < req.MinEdges || (req.MaxEdges != nil && *req.Edges > *req.MaxEdges)) {
		return 0, 0, fmt.Errorf("精确边数与边数范围矛盾")
	}
	if req.Connected && lo < n-1 {
		lo = n - 1
	}
	if hi > upper {
		hi = upper
	}
	if req.Edges != nil && *req.Edges > upper {
		return 0, 0, fmt.Errorf("边数超过当前约束的上界 %d", upper)
	}
	if lo > hi {
		return 0, 0, fmt.Errorf("边数范围与顶点数/连通性/无三角形等条件矛盾（有效范围 %d–%d）", lo, hi)
	}
	return lo, hi, nil
}

func candidateEdges(req GenerateRequest, target int, rng *rand.Rand) []GraphEdge {
	n := req.Vertices
	adj := make([][]bool, n)
	for i := range adj {
		adj[i] = make([]bool, n)
	}
	edges := make([]GraphEdge, 0, target)
	add := func(a, b int) {
		if a > b {
			a, b = b, a
		}
		adj[a][b], adj[b][a] = true, true
		edges = append(edges, GraphEdge{Source: a + 1, Target: b + 1})
	}
	colors := make([]int, n)
	if req.Bipartite {
		for i := range colors {
			colors[i] = rng.Intn(2)
		}
		if n > 1 {
			colors[0], colors[1] = 0, 1
		}
	}
	if req.Connected {
		order := rng.Perm(n)
		for i := 1; i < n; i++ {
			choices := []int{}
			for j := 0; j < i; j++ {
				if !req.Bipartite || colors[order[i]] != colors[order[j]] {
					choices = append(choices, order[j])
				}
			}
			if len(choices) == 0 {
				colors[order[i]] = 1 - colors[order[0]]
				choices = append(choices, order[0])
			}
			add(order[i], choices[rng.Intn(len(choices))])
		}
	}
	pairs := make([][2]int, 0, n*(n-1)/2)
	for a := 0; a < n; a++ {
		for b := a + 1; b < n; b++ {
			pairs = append(pairs, [2]int{a, b})
		}
	}
	rng.Shuffle(len(pairs), func(i, j int) { pairs[i], pairs[j] = pairs[j], pairs[i] })
	for _, pair := range pairs {
		if len(edges) >= target {
			break
		}
		a, b := pair[0], pair[1]
		if adj[a][b] || (req.Bipartite && colors[a] == colors[b]) {
			continue
		}
		blocked := false
		if req.TriangleFree {
			for v := 0; v < n; v++ {
				if adj[a][v] && adj[b][v] {
					blocked = true
					break
				}
			}
		}
		if req.Acyclic && reachable(adj, a, b) {
			blocked = true
		}
		if !blocked {
			add(a, b)
		}
	}
	sort.Slice(edges, func(i, j int) bool {
		if edges[i].Source != edges[j].Source {
			return edges[i].Source < edges[j].Source
		}
		return edges[i].Target < edges[j].Target
	})
	return edges
}

func adjacency(n int, edges []GraphEdge) [][]bool {
	adj := make([][]bool, n)
	for i := range adj {
		adj[i] = make([]bool, n)
	}
	for _, e := range edges {
		adj[e.Source-1][e.Target-1] = true
		adj[e.Target-1][e.Source-1] = true
	}
	return adj
}

func reachable(adj [][]bool, source, target int) bool {
	seen := make([]bool, len(adj))
	seen[source] = true
	queue := []int{source}
	for len(queue) > 0 {
		v := queue[0]
		queue = queue[1:]
		if v == target {
			return true
		}
		for w, edge := range adj[v] {
			if edge && !seen[w] {
				seen[w] = true
				queue = append(queue, w)
			}
		}
	}
	return false
}

type statistics struct {
	triangles, components int
	degrees               []int
	bipartite             bool
}

func graphStats(adj [][]bool) statistics {
	n := len(adj)
	s := statistics{degrees: make([]int, n), bipartite: true}
	color := make([]int, n)
	for a := 0; a < n; a++ {
		for b := 0; b < n; b++ {
			if adj[a][b] {
				s.degrees[a]++
			}
		}
		for b := a + 1; b < n; b++ {
			for c := b + 1; c < n; c++ {
				if adj[a][b] && adj[b][c] && adj[c][a] {
					s.triangles++
				}
			}
		}
	}
	for start := 0; start < n; start++ {
		if color[start] != 0 {
			continue
		}
		s.components++
		color[start] = 1
		queue := []int{start}
		for len(queue) > 0 {
			v := queue[0]
			queue = queue[1:]
			for w, edge := range adj[v] {
				if !edge {
					continue
				}
				if color[w] == 0 {
					color[w] = -color[v]
					queue = append(queue, w)
				} else if color[w] == color[v] {
					s.bipartite = false
				}
			}
		}
	}
	sort.Sort(sort.Reverse(sort.IntSlice(s.degrees)))
	return s
}

// isomorphic uses degree/neighbor-degree pruning and exact adjacency-preserving
// backtracking. decided=false means its work budget was exhausted.
func isomorphic(ctx context.Context, a, b [][]bool) (same, decided bool) {
	n := len(a)
	if n != len(b) {
		return false, true
	}
	labels := func(adj [][]bool) []string {
		d := make([]int, n)
		for i := range adj {
			for _, e := range adj[i] {
				if e {
					d[i]++
				}
			}
		}
		out := make([]string, n)
		for i := range adj {
			neighbors := []int{}
			for j, e := range adj[i] {
				if e {
					neighbors = append(neighbors, d[j])
				}
			}
			sort.Ints(neighbors)
			out[i] = fmt.Sprint(d[i], ":", neighbors)
		}
		return out
	}
	la, lb := labels(a), labels(b)
	sa, sb := append([]string(nil), la...), append([]string(nil), lb...)
	sort.Strings(sa)
	sort.Strings(sb)
	for i := range sa {
		if sa[i] != sb[i] {
			return false, true
		}
	}
	order := make([]int, n)
	for i := range order {
		order[i] = i
	}
	sort.Slice(order, func(i, j int) bool {
		ci, cj := 0, 0
		for _, l := range la {
			if l == la[order[i]] {
				ci++
			}
			if l == la[order[j]] {
				cj++
			}
		}
		return ci < cj
	})
	mapping := make([]int, n)
	for i := range mapping {
		mapping[i] = -1
	}
	used := make([]bool, n)
	steps := 0
	exhausted := false
	var visit func(int) bool
	visit = func(depth int) bool {
		steps++
		if steps > 200000 || ctx.Err() != nil {
			exhausted = true
			return false
		}
		if depth == n {
			return true
		}
		u := order[depth]
		for v := 0; v < n; v++ {
			if used[v] || la[u] != lb[v] {
				continue
			}
			compatible := true
			for j := 0; j < depth; j++ {
				w := order[j]
				if a[u][w] != b[v][mapping[w]] {
					compatible = false
					break
				}
			}
			if !compatible {
				continue
			}
			mapping[u] = v
			used[v] = true
			if visit(depth + 1) {
				return true
			}
			mapping[u] = -1
			used[v] = false
			if exhausted {
				return false
			}
		}
		return false
	}
	same = visit(0)
	return same, !exhausted
}

func graphID(vertices []int, edges []GraphEdge) string {
	data, _ := json.Marshal(struct {
		Vertices []int
		Edges    []GraphEdge
	}{vertices, edges})
	sum := sha256.Sum256(data)
	return fmt.Sprintf("graph-%x", sum[:10])
}

func countTriangles(n int, edges []GraphEdge) int { return graphStats(adjacency(n, edges)).triangles }
func isConnected(n int, edges []GraphEdge) bool {
	return graphStats(adjacency(n, edges)).components == 1
}

func buildGraphArtifact(n int, edges []GraphEdge, index int) (GraphArtifact, error) {
	g := graphlib.New(graphlib.IntHash)
	vertices := make([]int, n)
	for i := range vertices {
		vertices[i] = i + 1
		if err := g.AddVertex(vertices[i]); err != nil {
			return GraphArtifact{}, err
		}
	}
	for _, e := range edges {
		if err := g.AddEdge(e.Source, e.Target); err != nil {
			return GraphArtifact{}, err
		}
	}
	var dot bytes.Buffer
	if err := draw.DOT(g, &dot); err != nil {
		return GraphArtifact{}, err
	}
	stats := graphStats(adjacency(n, edges))
	var code []int
	var codeErr error
	method := "exact-minimum"
	if n <= 12 {
		code, codeErr = graphlib.MinimumIdentifyingCode(g)
	} else {
		code, codeErr = graphlib.IdentifyingCode(g)
		method = "greedy"
	}
	valid := false
	errText := ""
	if codeErr != nil {
		errText = codeErr.Error()
	} else {
		valid, codeErr = graphlib.IsIdentifyingCode(g, code)
		if codeErr != nil {
			errText = codeErr.Error()
		}
	}
	sort.Ints(code)
	distinctness := "exact-isomorphism"
	return GraphArtifact{ID: graphID(vertices, edges), Index: index, Vertices: vertices, Edges: edges, DOT: dot.String(), SVG: renderSVG(vertices, edges), GoSource: renderGoSource(vertices, edges), TriangleCount: stats.triangles, Connected: stats.components == 1, Bipartite: stats.bipartite, Components: stats.components, DegreeSequence: stats.degrees, IdentifyingCode: code, IdentifyingCodeValid: valid, IdentifyingCodeMethod: method, IdentifyingCodeError: errText, DistinctnessMethod: distinctness, GeneratedAt: time.Now().UTC()}, nil
}

func renderSVG(vertices []int, edges []GraphEdge) string {
	return renderSVGHighlighted(vertices, edges, nil, "")
}

func renderSVGHighlighted(vertices []int, edges []GraphEdge, code []int, color string) string {
	chosen := map[int]bool{}
	for _, v := range code {
		chosen[v] = true
	}
	const w, h = 640, 300
	if len(vertices) == 0 {
		return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 640 300"></svg>`
	}
	r := float64(95)
	cx, cy := 320.0, 150.0
	pos := map[int][2]float64{}
	for i, v := range vertices {
		angle := -math.Pi/2 + 2*math.Pi*float64(i)/float64(len(vertices))
		pos[v] = [2]float64{cx + r*math.Cos(angle), cy + r*math.Sin(angle)}
	}
	var b bytes.Buffer
	b.WriteString(fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d"><g stroke="#9aa8c7" stroke-width="2">`, w, h))
	for _, e := range edges {
		a, c := pos[e.Source], pos[e.Target]
		b.WriteString(fmt.Sprintf(`<line x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f"/>`, a[0], a[1], c[0], c[1]))
	}
	b.WriteString(`</g><g font-family="sans-serif" text-anchor="middle">`)
	for _, v := range vertices {
		p := pos[v]
		fill := "#3658d6"
		if chosen[v] {
			fill = color
			b.WriteString(fmt.Sprintf(`<circle cx="%.1f" cy="%.1f" r="23" fill="none" stroke="%s" stroke-width="2" opacity=".5"/>`, p[0], p[1], color))
		}
		b.WriteString(fmt.Sprintf(`<circle cx="%.1f" cy="%.1f" r="17" fill="%s"/><text x="%.1f" y="%.1f" dy=".35em" fill="white">%d</text>`, p[0], p[1], fill, p[0], p[1], v))
	}
	b.WriteString(`</g></svg>`)
	return b.String()
}

func renderGoSource(vertices []int, edges []GraphEdge) string {
	return renderGoSourceHighlighted(vertices, edges, nil, "")
}

func renderGoSourceHighlighted(vertices []int, edges []GraphEdge, code []int, color string) string {
	var b bytes.Buffer
	b.WriteString("// Run inside this repository: go run graph.go > graph.dot\npackage main\nimport (\"fmt\"; \"os\"; \"sort\"; graph \"github.com/dominikbraun/graph\"; \"github.com/dominikbraun/graph/draw\")\nfunc must(err error) { if err != nil { panic(err) } }\nfunc main() {\ng := graph.New(graph.IntHash)\n")
	b.WriteString("for _, v := range []int{")
	for _, v := range vertices {
		fmt.Fprintf(&b, "%d,", v)
	}
	if len(code) > 0 {
		b.WriteString("} { highlight := map[int]bool{")
		for _, v := range code {
			fmt.Fprintf(&b, "%d:true,", v)
		}
		fmt.Fprintf(&b, "}; if highlight[v] { must(g.AddVertex(v,graph.VertexAttribute(\"style\",\"filled\"),graph.VertexAttribute(\"fillcolor\",%q))) } else { must(g.AddVertex(v)) } }\n", color)
	} else {
		b.WriteString("} { must(g.AddVertex(v)) }\n")
	}
	b.WriteString("for _, e := range [][2]int{\n")
	for _, e := range edges {
		fmt.Fprintf(&b, "{%d,%d},\n", e.Source, e.Target)
	}
	b.WriteString("} { must(g.AddEdge(e[0],e[1])) }\n")
	method := "MinimumIdentifyingCode"
	if len(vertices) > 12 {
		method = "IdentifyingCode"
	}
	fmt.Fprintf(&b, "code, err := graph.%s(g)\nif err == nil { sort.Ints(code); fmt.Fprintln(os.Stderr, \"Identifying code:\", code) } else { fmt.Fprintln(os.Stderr, err) }\nmust(draw.DOT(g,os.Stdout))\n}\n", method)
	source, err := format.Source(b.Bytes())
	if err != nil {
		return b.String()
	}
	return string(source)
}
