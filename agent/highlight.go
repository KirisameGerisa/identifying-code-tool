package agent

import (
	"bytes"
	"fmt"
	"strings"

	graphlib "github.com/dominikbraun/graph"
	"github.com/dominikbraun/graph/draw"
)

// highlightSession changes only presentation. Vertex labels, edges, graph IDs,
// and the selected code are kept, and the original validator is run again.
func (s *Service) highlightSession(sessionID string, indices []int) (ChatResponse, error) {
	graphs, err := s.sessionGraphs(sessionID)
	if err != nil {
		return ChatResponse{}, err
	}
	if len(indices) == 0 {
		return ChatResponse{}, fmt.Errorf("请指定需要高亮的图编号")
	}
	for _, index := range indices {
		if index < 1 || index > len(graphs) {
			return ChatResponse{}, fmt.Errorf("图编号 %d 超出 1–%d", index, len(graphs))
		}
	}
	response := ChatResponse{Mode: "local", Tools: []ToolTrace{{Name: "highlight_graphs", Status: "ok"}}}
	colors := []string{"#e69320", "#d45a99", "#8b5cf6", "#158054"}
	parts := []string{}
	for i, index := range indices {
		g := &graphs[index-1]
		item := HighlightResult{GraphIndex: index, GraphID: g.ID, IdentifyingCode: g.IdentifyingCode, Color: colors[i%len(colors)]}
		original := graphlib.New(graphlib.IntHash)
		for _, v := range g.Vertices {
			if err := original.AddVertex(v); err != nil {
				return response, err
			}
		}
		for _, e := range g.Edges {
			if err := original.AddEdge(e.Source, e.Target); err != nil {
				return response, err
			}
		}
		valid, validationErr := graphlib.IsIdentifyingCode(original, g.IdentifyingCode)
		if !g.IdentifyingCodeValid || validationErr != nil || !valid {
			item.Error = g.IdentifyingCodeError
			if validationErr != nil {
				item.Error = validationErr.Error()
			}
			if item.Error == "" {
				item.Error = "当前图没有已验证的识别码"
			}
			parts = append(parts, fmt.Sprintf("图%d：无法高亮，%s", index, item.Error))
		} else {
			item.Valid = true
			g.HighlightVertices = append([]int(nil), g.IdentifyingCode...)
			g.HighlightColor = item.Color
			chosen := map[int]bool{}
			for _, v := range g.HighlightVertices {
				chosen[v] = true
			}
			visual := graphlib.New(graphlib.IntHash)
			for _, v := range g.Vertices {
				if chosen[v] {
					err = visual.AddVertex(v, graphlib.VertexAttribute("style", "filled"), graphlib.VertexAttribute("fillcolor", item.Color))
				} else {
					err = visual.AddVertex(v)
				}
				if err != nil {
					return response, err
				}
			}
			for _, e := range g.Edges {
				if err := visual.AddEdge(e.Source, e.Target); err != nil {
					return response, err
				}
			}
			var dot bytes.Buffer
			if err := draw.DOT(visual, &dot); err != nil {
				return response, err
			}
			g.DOT = dot.String()
			g.SVG = renderSVGHighlighted(g.Vertices, g.Edges, g.HighlightVertices, g.HighlightColor)
			g.GoSource = renderGoSourceHighlighted(g.Vertices, g.Edges, g.HighlightVertices, g.HighlightColor)
			parts = append(parts, fmt.Sprintf("图%d 的识别码 %v 已高亮", index, g.IdentifyingCode))
		}
		response.Highlights = append(response.Highlights, item)
	}
	response.Graphs = graphs
	response.Reply = strings.Join(parts, "；") + "。保持原图的顶点、边和编号。"
	return response, nil
}
