package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"text/template"

	"github.com/dominikbraun/graph"
	"github.com/dominikbraun/graph/draw"
)

var edges = [][2]int{
	{1, 2},
	{1, 4},
	{2, 3},
	{2, 4},
	{2, 5},
	{2, 7},
	{2, 8},
	{3, 7},
	{4, 6},
	{4, 7},
	{5, 7},
	{6, 8},
}

var positions = map[int]point{
	1: {X: 140, Y: 125},
	2: {X: 370, Y: 135},
	3: {X: 600, Y: 125},
	4: {X: 240, Y: 290},
	5: {X: 620, Y: 300},
	6: {X: 260, Y: 455},
	7: {X: 480, Y: 290},
	8: {X: 480, Y: 455},
}

func main() {
	outputDirectory := flag.String(
		"output",
		"examples/identifying-code/output",
		"directory for generated DOT, SVG, and JSON files",
	)
	flag.Parse()

	g, err := buildGraph(nil)
	check(err)

	code, err := graph.MinimumIdentifyingCode(g)
	check(err)
	sort.Ints(code)

	valid, err := graph.IsIdentifyingCode(g, code)
	check(err)
	if !valid {
		check(fmt.Errorf("minimum identifying code %v did not pass validation", code))
	}

	check(os.MkdirAll(*outputDirectory, 0o755))
	check(writeDOT(g, filepath.Join(*outputDirectory, "graph.dot")))
	check(writeSVG(
		filepath.Join(*outputDirectory, "graph.svg"),
		"Generated 8-vertex graph",
		"8 vertices | 12 edges",
		nil,
	))

	highlightedGraph, err := buildGraph(code)
	check(err)
	check(writeDOT(highlightedGraph, filepath.Join(*outputDirectory, "minimum-identifying-code.dot")))
	check(writeSVG(
		filepath.Join(*outputDirectory, "minimum-identifying-code.svg"),
		"Minimum identifying code",
		fmt.Sprintf("C = %v | size %d", code, len(code)),
		code,
	))
	check(writeResult(filepath.Join(*outputDirectory, "result.json"), code))

	fmt.Printf("vertices: [1 2 3 4 5 6 7 8]\n")
	fmt.Printf("edges: %v\n", edges)
	fmt.Printf("minimum identifying code: %v\n", code)
	fmt.Printf("code size: %d\n", len(code))
	fmt.Printf("validated: %t\n", valid)
}

func buildGraph(code []int) (graph.Graph[int, int], error) {
	codeVertices := make(map[int]struct{}, len(code))
	for _, vertex := range code {
		codeVertices[vertex] = struct{}{}
	}

	g := graph.New(graph.IntHash)
	for vertex := 1; vertex <= 8; vertex++ {
		options := []func(*graph.VertexProperties){
			graph.VertexAttribute("shape", "circle"),
		}
		if _, highlighted := codeVertices[vertex]; highlighted {
			options = append(options,
				graph.VertexAttribute("style", "filled"),
				graph.VertexAttribute("fillcolor", "seagreen3"),
				graph.VertexAttribute("peripheries", "2"),
			)
		}
		if err := g.AddVertex(vertex, options...); err != nil {
			return nil, fmt.Errorf("failed to add vertex %d: %w", vertex, err)
		}
	}

	for _, edge := range edges {
		if err := g.AddEdge(edge[0], edge[1]); err != nil {
			return nil, fmt.Errorf("failed to add edge %v: %w", edge, err)
		}
	}
	return g, nil
}

func writeDOT(g graph.Graph[int, int], path string) error {
	file, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("failed to create %s: %w", path, err)
	}
	defer file.Close()

	if err := draw.DOT(g, file, draw.GraphAttribute("layout", "neato")); err != nil {
		return fmt.Errorf("failed to write %s: %w", path, err)
	}
	return nil
}

type point struct {
	X int
	Y int
}

type svgVertex struct {
	ID          int
	X           int
	Y           int
	Highlighted bool
}

type svgEdge struct {
	SourceX int
	SourceY int
	TargetX int
	TargetY int
}

type svgData struct {
	Title      string
	Subtitle   string
	ShowLegend bool
	Vertices   []svgVertex
	Edges      []svgEdge
}

func writeSVG(path, title, subtitle string, code []int) error {
	highlighted := make(map[int]struct{}, len(code))
	for _, vertex := range code {
		highlighted[vertex] = struct{}{}
	}

	data := svgData{
		Title:      title,
		Subtitle:   subtitle,
		ShowLegend: len(code) > 0,
		Vertices:   make([]svgVertex, 0, len(positions)),
		Edges:      make([]svgEdge, 0, len(edges)),
	}
	for _, edge := range edges {
		source := positions[edge[0]]
		target := positions[edge[1]]
		data.Edges = append(data.Edges, svgEdge{
			SourceX: source.X,
			SourceY: source.Y,
			TargetX: target.X,
			TargetY: target.Y,
		})
	}
	for vertex := 1; vertex <= 8; vertex++ {
		position := positions[vertex]
		_, isHighlighted := highlighted[vertex]
		data.Vertices = append(data.Vertices, svgVertex{
			ID:          vertex,
			X:           position.X,
			Y:           position.Y,
			Highlighted: isHighlighted,
		})
	}

	file, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("failed to create %s: %w", path, err)
	}
	defer file.Close()

	tpl, err := template.New("graph").Parse(svgTemplate)
	if err != nil {
		return fmt.Errorf("failed to parse SVG template: %w", err)
	}
	if err := tpl.Execute(file, data); err != nil {
		return fmt.Errorf("failed to write %s: %w", path, err)
	}
	return nil
}

func writeResult(path string, code []int) error {
	result := struct {
		Vertices               []int    `json:"vertices"`
		Edges                  [][2]int `json:"edges"`
		MinimumIdentifyingCode []int    `json:"minimum_identifying_code"`
	}{
		Vertices:               []int{1, 2, 3, 4, 5, 6, 7, 8},
		Edges:                  edges,
		MinimumIdentifyingCode: code,
	}

	encoded, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to encode result: %w", err)
	}
	encoded = append(encoded, '\n')
	if err := os.WriteFile(path, encoded, 0o644); err != nil {
		return fmt.Errorf("failed to write %s: %w", path, err)
	}
	return nil
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

const svgTemplate = `<svg xmlns="http://www.w3.org/2000/svg" width="760" height="560" viewBox="0 0 760 560" role="img" aria-labelledby="title description">
  <title id="title">{{.Title}}</title>
  <desc id="description">{{.Subtitle}}</desc>
  <rect width="760" height="560" fill="#f8fafc"/>
  <text x="40" y="42" fill="#172033" font-family="Segoe UI, Arial, sans-serif" font-size="22" font-weight="500">{{.Title}}</text>
  <text x="40" y="68" fill="#526071" font-family="Segoe UI, Arial, sans-serif" font-size="14">{{.Subtitle}}</text>
  {{range .Edges}}<line x1="{{.SourceX}}" y1="{{.SourceY}}" x2="{{.TargetX}}" y2="{{.TargetY}}" stroke="#7b8794" stroke-width="2"/>
  {{end}}{{range .Vertices}}{{if .Highlighted}}<circle cx="{{.X}}" cy="{{.Y}}" r="30" fill="none" stroke="#0f766e" stroke-width="3"/>
  <circle cx="{{.X}}" cy="{{.Y}}" r="24" fill="#0f766e" stroke="#0b5d57" stroke-width="2"/>
  <text x="{{.X}}" y="{{.Y}}" dy="0.35em" text-anchor="middle" fill="#ffffff" font-family="Segoe UI, Arial, sans-serif" font-size="17" font-weight="500">{{.ID}}</text>{{else}}<circle cx="{{.X}}" cy="{{.Y}}" r="24" fill="#ffffff" stroke="#344256" stroke-width="2"/>
  <text x="{{.X}}" y="{{.Y}}" dy="0.35em" text-anchor="middle" fill="#172033" font-family="Segoe UI, Arial, sans-serif" font-size="17" font-weight="500">{{.ID}}</text>{{end}}
  {{end}}{{if .ShowLegend}}<g transform="translate(40,520)"><circle cx="8" cy="-5" r="8" fill="#0f766e"/><circle cx="8" cy="-5" r="12" fill="none" stroke="#0f766e" stroke-width="2"/><text x="30" y="0" fill="#526071" font-family="Segoe UI, Arial, sans-serif" font-size="13">Minimum code vertex</text></g>{{end}}
</svg>
`
