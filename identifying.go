package graph

import (
	"encoding/binary"
	"errors"
	"fmt"
	mathbits "math/bits"
	"sort"
)

var (
	// ErrNoIdentifyingCode reports that two vertices have the same closed
	// neighborhood. Such a graph cannot have an identifying code.
	ErrNoIdentifyingCode = errors.New("graph has no identifying code")

	// ErrIdentifyingCodeRequiresUndirected reports an attempt to compute or
	// validate an identifying code on a directed graph.
	ErrIdentifyingCodeRequiresUndirected = errors.New("identifying codes require an undirected graph")
)

// IdentifyingCode returns an inclusion-minimal identifying code using a greedy
// hitting-set algorithm. It is normally much faster than
// MinimumIdentifyingCode, but its result is not guaranteed to have minimum
// cardinality.
//
// An identifying code C is a set of vertices such that every closed
// neighborhood N[v] meets C and N[u] intersect C differs from N[v] intersect C
// for every u != v. IdentifyingCode only works on undirected graphs.
func IdentifyingCode[K comparable, T any](g Graph[K, T]) ([]K, error) {
	problem, vertices, err := makeIdentifyingProblem(g)
	if err != nil {
		return nil, err
	}

	code, ok := greedyCompletion(problem, allConstraints(problem), allVertices(problem.vertexCount))
	if !ok {
		// This should only be reachable if the constraint construction changes:
		// for a twin-free graph, taking all vertices always satisfies every
		// identifying-code constraint.
		return nil, ErrNoIdentifyingCode
	}
	return identifyingCodeHashes(vertices, minimizeCode(problem, code)), nil
}

// MinimumIdentifyingCode returns an identifying code of minimum
// cardinality. Minimum identifying code is NP-hard, so this exact
// branch-and-bound search may take exponential time on large graphs. Use
// IdentifyingCode when a small valid code is sufficient.
func MinimumIdentifyingCode[K comparable, T any](g Graph[K, T]) ([]K, error) {
	problem, vertices, err := makeIdentifyingProblem(g)
	if err != nil {
		return nil, err
	}

	initial, ok := greedyCompletion(problem, allConstraints(problem), allVertices(problem.vertexCount))
	if !ok {
		return nil, ErrNoIdentifyingCode
	}
	initial = minimizeCode(problem, initial)

	solver := exactSolver{
		problem:  problem,
		best:     append([]int(nil), initial...),
		bestSize: len(initial),
	}
	solver.search(nil, allVertices(problem.vertexCount), allConstraints(problem))
	sort.Ints(solver.best)
	return identifyingCodeHashes(vertices, solver.best), nil
}

// IsIdentifyingCode reports whether code is an identifying code for the
// supplied graph. Repeated vertices in code are harmless. A code containing a
// hash that isn't part of the graph returns ErrVertexNotFound.
func IsIdentifyingCode[K comparable, T any](g Graph[K, T], code []K) (bool, error) {
	neighborhoods, _, vertexIndices, err := identifyingClosedNeighborhoods(g)
	if err != nil {
		return false, err
	}

	chosen := newBitSet(len(neighborhoods))
	for _, hash := range code {
		vertex, ok := vertexIndices[hash]
		if !ok {
			return false, fmt.Errorf("code contains unknown vertex %v: %w", hash, ErrVertexNotFound)
		}
		chosen.set(vertex)
	}

	signatures := make([]bitSet, len(neighborhoods))
	for vertex, neighborhood := range neighborhoods {
		signatures[vertex] = neighborhood.and(chosen)
		if signatures[vertex].empty() {
			return false, nil
		}
	}
	for u := 0; u < len(neighborhoods); u++ {
		for v := u + 1; v < len(neighborhoods); v++ {
			if signatures[u].equal(signatures[v]) {
				return false, nil
			}
		}
	}
	return true, nil
}

func identifyingCodeHashes[K comparable](vertices []K, code []int) []K {
	hashes := make([]K, len(code))
	for index, vertex := range code {
		hashes[index] = vertices[vertex]
	}
	return hashes
}

type identifyingProblem struct {
	vertexCount int
	constraints []bitSet // Candidate vertices that can satisfy each constraint.
	covers      []bitSet // Constraints satisfied by each candidate vertex.
}

// An identifying code is exactly a hitting set of these constraints:
//   - N[v] for every vertex v (domination), and
//   - N[u] symmetric-difference N[v] for every u < v (separation).
func makeIdentifyingProblem[K comparable, T any](g Graph[K, T]) (*identifyingProblem, []K, error) {
	neighborhoods, vertices, _, err := identifyingClosedNeighborhoods(g)
	if err != nil {
		return nil, nil, err
	}
	vertexCount := len(vertices)

	constraints := make([]bitSet, 0, reasonableConstraintCapacity(vertexCount))
	for _, neighborhood := range neighborhoods {
		constraints = append(constraints, neighborhood.clone())
	}
	for u := 0; u < vertexCount; u++ {
		for v := u + 1; v < vertexCount; v++ {
			separators := neighborhoods[u].xor(neighborhoods[v])
			if separators.empty() {
				return nil, nil, fmt.Errorf(
					"%w: vertices %v and %v have the same closed neighborhood",
					ErrNoIdentifyingCode, vertices[u], vertices[v],
				)
			}
			constraints = append(constraints, separators)
		}
	}

	constraints = reduceConstraints(constraints)
	covers := make([]bitSet, vertexCount)
	for vertex := range covers {
		covers[vertex] = newBitSet(len(constraints))
	}
	for constraintIndex, candidates := range constraints {
		candidates.each(func(vertex int) {
			if vertex < vertexCount {
				covers[vertex].set(constraintIndex)
			}
		})
	}

	return &identifyingProblem{
		vertexCount: vertexCount,
		constraints: constraints,
		covers:      covers,
	}, vertices, nil
}

func identifyingClosedNeighborhoods[K comparable, T any](
	g Graph[K, T],
) ([]bitSet, []K, map[K]int, error) {
	if g.Traits().IsDirected {
		return nil, nil, nil, ErrIdentifyingCodeRequiresUndirected
	}

	adjacencyMap, err := g.AdjacencyMap()
	if err != nil {
		return nil, nil, nil, fmt.Errorf("failed to get adjacency map: %w", err)
	}

	vertices := make([]K, 0, len(adjacencyMap))
	vertexIndices := make(map[K]int, len(adjacencyMap))
	for hash := range adjacencyMap {
		vertexIndices[hash] = len(vertices)
		vertices = append(vertices, hash)
	}

	neighborhoods := make([]bitSet, len(vertices))
	for vertex := range vertices {
		neighborhoods[vertex] = newBitSet(len(vertices))
		neighborhoods[vertex].set(vertex)
	}
	for source, adjacencies := range adjacencyMap {
		sourceIndex := vertexIndices[source]
		for target := range adjacencies {
			targetIndex, ok := vertexIndices[target]
			if !ok {
				return nil, nil, nil, fmt.Errorf(
					"adjacency map contains unknown vertex %v: %w",
					target, ErrVertexNotFound,
				)
			}
			neighborhoods[sourceIndex].set(targetIndex)
		}
	}

	return neighborhoods, vertices, vertexIndices, nil
}

// reduceConstraints removes duplicate constraints and supersets. If A is a
// constraint and A is contained in B, every code hitting A also hits B, so B
// cannot affect the result.
func reduceConstraints(constraints []bitSet) []bitSet {
	seen := make(map[string]struct{}, len(constraints))
	unique := make([]bitSet, 0, len(constraints))
	for _, constraint := range constraints {
		key := constraint.key()
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		unique = append(unique, constraint)
	}

	sort.Slice(unique, func(i, j int) bool {
		leftCount, rightCount := unique[i].count(), unique[j].count()
		if leftCount != rightCount {
			return leftCount < rightCount
		}
		return unique[i].less(unique[j])
	})

	// Pairwise subset reduction is quadratic. Above this size, deduplication
	// still preserves correctness and avoids making preprocessing dominate an
	// already difficult exact problem.
	const subsetReductionLimit = 8192
	if len(unique) > subsetReductionLimit {
		return unique
	}

	reduced := make([]bitSet, 0, len(unique))
	for _, candidate := range unique {
		redundant := false
		for _, kept := range reduced {
			if kept.subsetOf(candidate) {
				redundant = true
				break
			}
		}
		if !redundant {
			reduced = append(reduced, candidate)
		}
	}
	return reduced
}

func reasonableConstraintCapacity(vertexCount int) int {
	// Avoid integer overflow and huge speculative allocations. The slice will
	// grow normally when the graph is larger.
	if vertexCount <= 0 || vertexCount > 4096 {
		return maxInt(vertexCount, 0)
	}
	return vertexCount + vertexCount*(vertexCount-1)/2
}

func allVertices(vertexCount int) bitSet {
	vertices := newBitSet(vertexCount)
	for vertex := 0; vertex < vertexCount; vertex++ {
		vertices.set(vertex)
	}
	return vertices
}

func allConstraints(problem *identifyingProblem) bitSet {
	constraints := newBitSet(len(problem.constraints))
	for index := range problem.constraints {
		constraints.set(index)
	}
	return constraints
}

func greedyCompletion(problem *identifyingProblem, uncovered, available bitSet) ([]int, bool) {
	selected := make([]int, 0)
	for !uncovered.empty() {
		bestVertex, bestGain := -1, 0
		available.each(func(vertex int) {
			if vertex >= problem.vertexCount {
				return
			}
			gain := problem.covers[vertex].countAnd(uncovered)
			if gain > bestGain || (gain == bestGain && gain > 0 && (bestVertex < 0 || vertex < bestVertex)) {
				bestVertex, bestGain = vertex, gain
			}
		})
		if bestVertex < 0 {
			return nil, false
		}
		selected = append(selected, bestVertex)
		available.clear(bestVertex)
		uncovered.andNotInPlace(problem.covers[bestVertex])
	}
	return selected, true
}

func minimizeCode(problem *identifyingProblem, code []int) []int {
	result := append([]int(nil), code...)
	sort.Ints(result)
	chosen := newBitSet(problem.vertexCount)
	for _, vertex := range result {
		chosen.set(vertex)
	}

	// Remove larger-numbered redundant vertices first for deterministic output.
	for i := len(result) - 1; i >= 0; i-- {
		vertex := result[i]
		chosen.clear(vertex)
		if hitsEveryConstraint(problem, chosen) {
			result = append(result[:i], result[i+1:]...)
		} else {
			chosen.set(vertex)
		}
	}
	return result
}

func hitsEveryConstraint(problem *identifyingProblem, chosen bitSet) bool {
	for _, constraint := range problem.constraints {
		if !constraint.intersects(chosen) {
			return false
		}
	}
	return true
}

type exactSolver struct {
	problem  *identifyingProblem
	best     []int
	bestSize int
}

func (solver *exactSolver) search(selected []int, available, uncovered bitSet) {
	if uncovered.empty() {
		solver.consider(selected)
		return
	}
	if len(selected) >= solver.bestSize {
		return
	}

	// A quick feasible completion frequently tightens the global upper bound
	// before the more expensive lower-bound and branching work.
	if completion, ok := greedyCompletion(solver.problem, uncovered.clone(), available.clone()); ok {
		candidate := append(append([]int(nil), selected...), completion...)
		solver.consider(minimizeCode(solver.problem, candidate))
	}

	lowerBound, feasible := solver.lowerBound(available, uncovered)
	if !feasible || len(selected)+lowerBound >= solver.bestSize {
		return
	}

	constraintIndex, ok := solver.tightestConstraint(available, uncovered)
	if !ok {
		return
	}
	candidates := solver.problem.constraints[constraintIndex].and(available).indices()
	sort.Slice(candidates, func(i, j int) bool {
		leftGain := solver.problem.covers[candidates[i]].countAnd(uncovered)
		rightGain := solver.problem.covers[candidates[j]].countAnd(uncovered)
		if leftGain != rightGain {
			return leftGain > rightGain
		}
		return candidates[i] < candidates[j]
	})

	// The branches partition solutions by the first selected candidate of the
	// chosen constraint. This prevents exploring the same set in many orders.
	remaining := available.clone()
	for _, vertex := range candidates {
		if !remaining.has(vertex) {
			continue
		}
		childAvailable := remaining.clone()
		childAvailable.clear(vertex)
		childUncovered := uncovered.clone()
		childUncovered.andNotInPlace(solver.problem.covers[vertex])

		selected = append(selected, vertex)
		solver.search(selected, childAvailable, childUncovered)
		selected = selected[:len(selected)-1]
		remaining.clear(vertex)
	}
}

func (solver *exactSolver) consider(candidate []int) {
	if len(candidate) >= solver.bestSize {
		return
	}
	solver.best = append(solver.best[:0], candidate...)
	solver.bestSize = len(candidate)
}

func (solver *exactSolver) tightestConstraint(available, uncovered bitSet) (int, bool) {
	bestIndex, bestSize := -1, int(^uint(0)>>1)
	feasible := true
	uncovered.each(func(index int) {
		if !feasible || index >= len(solver.problem.constraints) {
			return
		}
		size := solver.problem.constraints[index].countAnd(available)
		if size == 0 {
			feasible = false
			return
		}
		if size < bestSize {
			bestIndex, bestSize = index, size
		}
	})
	return bestIndex, feasible && bestIndex >= 0
}

func (solver *exactSolver) lowerBound(available, uncovered bitSet) (int, bool) {
	maxCoverage := 0
	available.each(func(vertex int) {
		if vertex < solver.problem.vertexCount {
			maxCoverage = maxInt(maxCoverage, solver.problem.covers[vertex].countAnd(uncovered))
		}
	})
	if maxCoverage == 0 {
		return 0, false
	}
	coverageBound := (uncovered.count() + maxCoverage - 1) / maxCoverage

	indices := uncovered.indices()
	for _, index := range indices {
		if solver.problem.constraints[index].countAnd(available) == 0 {
			return 0, false
		}
	}
	sort.Slice(indices, func(i, j int) bool {
		left := solver.problem.constraints[indices[i]].countAnd(available)
		right := solver.problem.constraints[indices[j]].countAnd(available)
		if left != right {
			return left < right
		}
		return indices[i] < indices[j]
	})

	// Pairwise-disjoint candidate sets require distinct selected vertices.
	usedCandidates := newBitSet(solver.problem.vertexCount)
	disjointBound := 0
	for _, index := range indices {
		candidates := solver.problem.constraints[index].and(available)
		if candidates.empty() {
			return 0, false
		}
		if !candidates.intersects(usedCandidates) {
			usedCandidates.orInPlace(candidates)
			disjointBound++
		}
	}
	return maxInt(coverageBound, disjointBound), true
}

func maxInt(left, right int) int {
	if left > right {
		return left
	}
	return right
}

type bitSet []uint64

func newBitSet(size int) bitSet {
	return make(bitSet, (size+63)/64)
}

func (set bitSet) set(index int) {
	set[index>>6] |= uint64(1) << uint(index&63)
}

func (set bitSet) clear(index int) {
	set[index>>6] &^= uint64(1) << uint(index&63)
}

func (set bitSet) has(index int) bool {
	return set[index>>6]&(uint64(1)<<uint(index&63)) != 0
}

func (set bitSet) empty() bool {
	for _, word := range set {
		if word != 0 {
			return false
		}
	}
	return true
}

func (set bitSet) count() int {
	total := 0
	for _, word := range set {
		total += mathbits.OnesCount64(word)
	}
	return total
}

func (set bitSet) countAnd(other bitSet) int {
	total := 0
	for index, word := range set {
		total += mathbits.OnesCount64(word & other[index])
	}
	return total
}

func (set bitSet) clone() bitSet {
	return append(bitSet(nil), set...)
}

func (set bitSet) and(other bitSet) bitSet {
	result := make(bitSet, len(set))
	for index, word := range set {
		result[index] = word & other[index]
	}
	return result
}

func (set bitSet) xor(other bitSet) bitSet {
	result := make(bitSet, len(set))
	for index, word := range set {
		result[index] = word ^ other[index]
	}
	return result
}

func (set bitSet) andNotInPlace(other bitSet) {
	for index := range set {
		set[index] &^= other[index]
	}
}

func (set bitSet) orInPlace(other bitSet) {
	for index := range set {
		set[index] |= other[index]
	}
}

func (set bitSet) intersects(other bitSet) bool {
	for index, word := range set {
		if word&other[index] != 0 {
			return true
		}
	}
	return false
}

func (set bitSet) equal(other bitSet) bool {
	if len(set) != len(other) {
		return false
	}
	for index, word := range set {
		if word != other[index] {
			return false
		}
	}
	return true
}

func (set bitSet) subsetOf(other bitSet) bool {
	for index, word := range set {
		if word&^other[index] != 0 {
			return false
		}
	}
	return true
}

func (set bitSet) less(other bitSet) bool {
	for index := len(set) - 1; index >= 0; index-- {
		if set[index] != other[index] {
			return set[index] < other[index]
		}
	}
	return false
}

func (set bitSet) indices() []int {
	result := make([]int, 0, set.count())
	set.each(func(index int) {
		result = append(result, index)
	})
	return result
}

func (set bitSet) each(visit func(int)) {
	for wordIndex, word := range set {
		for word != 0 {
			bitIndex := mathbits.TrailingZeros64(word)
			visit(wordIndex*64 + bitIndex)
			word &^= uint64(1) << uint(bitIndex)
		}
	}
}

func (set bitSet) key() string {
	encoded := make([]byte, len(set)*8)
	for index, word := range set {
		binary.LittleEndian.PutUint64(encoded[index*8:], word)
	}
	return string(encoded)
}
