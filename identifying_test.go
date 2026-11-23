package graph

import (
	"errors"
	"testing"
)

func TestIdentifyingCode(t *testing.T) {
	g := identifyingTestGraph(t, 3, [][2]int{{0, 1}, {1, 2}})

	code, err := IdentifyingCode(g)
	if err != nil {
		t.Fatalf("unexpected identifying code error: %s", err)
	}

	valid, err := IsIdentifyingCode(g, code)
	if err != nil {
		t.Fatalf("unexpected identifying code validation error: %s", err)
	}
	if !valid {
		t.Fatalf("expected %v to be an identifying code", code)
	}
}

func TestMinimumIdentifyingCode(t *testing.T) {
	g := identifyingTestGraph(t, 4, [][2]int{{0, 1}, {1, 2}, {2, 3}, {3, 0}})

	code, err := MinimumIdentifyingCode(g)
	if err != nil {
		t.Fatalf("unexpected minimum identifying code error: %s", err)
	}
	if len(code) != 3 {
		t.Fatalf("expected a minimum code of size 3, got %v", code)
	}

	valid, err := IsIdentifyingCode(g, code)
	if err != nil {
		t.Fatalf("unexpected identifying code validation error: %s", err)
	}
	if !valid {
		t.Fatalf("expected %v to be an identifying code", code)
	}
}

func TestIdentifyingCodeWithClosedTwins(t *testing.T) {
	g := identifyingTestGraph(t, 2, [][2]int{{0, 1}})

	_, err := IdentifyingCode(g)
	if !errors.Is(err, ErrNoIdentifyingCode) {
		t.Fatalf("expected ErrNoIdentifyingCode, got %v", err)
	}

	_, err = MinimumIdentifyingCode(g)
	if !errors.Is(err, ErrNoIdentifyingCode) {
		t.Fatalf("expected ErrNoIdentifyingCode, got %v", err)
	}
}

func TestIdentifyingCodeRejectsDirectedGraph(t *testing.T) {
	g := New(IntHash, Directed())
	if err := g.AddVertex(0); err != nil {
		t.Fatalf("failed to add vertex: %s", err)
	}

	_, err := IdentifyingCode(g)
	if !errors.Is(err, ErrIdentifyingCodeRequiresUndirected) {
		t.Fatalf("expected ErrIdentifyingCodeRequiresUndirected, got %v", err)
	}

	_, err = IsIdentifyingCode(g, []int{0})
	if !errors.Is(err, ErrIdentifyingCodeRequiresUndirected) {
		t.Fatalf("expected ErrIdentifyingCodeRequiresUndirected, got %v", err)
	}
}

func TestIsIdentifyingCodeRejectsUnknownVertex(t *testing.T) {
	g := identifyingTestGraph(t, 1, nil)

	_, err := IsIdentifyingCode(g, []int{1})
	if !errors.Is(err, ErrVertexNotFound) {
		t.Fatalf("expected ErrVertexNotFound, got %v", err)
	}
}

func TestMinimumIdentifyingCodeAgainstBruteForce(t *testing.T) {
	for vertexCount := 0; vertexCount <= 5; vertexCount++ {
		edges := completeEdgeList(vertexCount)
		graphCount := 1 << len(edges)

		for graphMask := 0; graphMask < graphCount; graphMask++ {
			selectedEdges := make([][2]int, 0)
			for edgeIndex, edge := range edges {
				if graphMask&(1<<edgeIndex) != 0 {
					selectedEdges = append(selectedEdges, edge)
				}
			}
			g := identifyingTestGraph(t, vertexCount, selectedEdges)

			expectedSize, exists := bruteForceIdentifyingCodeSize(t, g, vertexCount)
			code, err := MinimumIdentifyingCode(g)
			if !exists {
				if !errors.Is(err, ErrNoIdentifyingCode) {
					t.Fatalf(
						"n=%d graph=%b: expected ErrNoIdentifyingCode, got code %v and error %v",
						vertexCount, graphMask, code, err,
					)
				}
				continue
			}
			if err != nil {
				t.Fatalf("n=%d graph=%b: unexpected error: %s", vertexCount, graphMask, err)
			}
			if len(code) != expectedSize {
				t.Fatalf(
					"n=%d graph=%b: expected minimum size %d, got %v",
					vertexCount, graphMask, expectedSize, code,
				)
			}

			valid, validationErr := IsIdentifyingCode(g, code)
			if validationErr != nil {
				t.Fatalf("n=%d graph=%b: validation error: %s", vertexCount, graphMask, validationErr)
			}
			if !valid {
				t.Fatalf("n=%d graph=%b: returned code %v is invalid", vertexCount, graphMask, code)
			}
		}
	}
}

func identifyingTestGraph(t *testing.T, vertexCount int, edges [][2]int) Graph[int, int] {
	t.Helper()

	g := New(IntHash)
	for vertex := 0; vertex < vertexCount; vertex++ {
		if err := g.AddVertex(vertex); err != nil {
			t.Fatalf("failed to add vertex %d: %s", vertex, err)
		}
	}
	for _, edge := range edges {
		if err := g.AddEdge(edge[0], edge[1]); err != nil {
			t.Fatalf("failed to add edge %v: %s", edge, err)
		}
	}
	return g
}

func completeEdgeList(vertexCount int) [][2]int {
	edges := make([][2]int, 0, vertexCount*(vertexCount-1)/2)
	for source := 0; source < vertexCount; source++ {
		for target := source + 1; target < vertexCount; target++ {
			edges = append(edges, [2]int{source, target})
		}
	}
	return edges
}

func bruteForceIdentifyingCodeSize(t *testing.T, g Graph[int, int], vertexCount int) (int, bool) {
	t.Helper()

	for codeSize := 0; codeSize <= vertexCount; codeSize++ {
		for codeMask := 0; codeMask < 1<<vertexCount; codeMask++ {
			if countSetBits(codeMask) != codeSize {
				continue
			}

			code := make([]int, 0, codeSize)
			for vertex := 0; vertex < vertexCount; vertex++ {
				if codeMask&(1<<vertex) != 0 {
					code = append(code, vertex)
				}
			}
			valid, err := IsIdentifyingCode(g, code)
			if err != nil {
				t.Fatalf("failed to validate candidate code %v: %s", code, err)
			}
			if valid {
				return codeSize, true
			}
		}
	}
	return 0, false
}

func countSetBits(value int) int {
	count := 0
	for value != 0 {
		count += value & 1
		value >>= 1
	}
	return count
}
