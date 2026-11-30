package graph

import (
	"fmt"
	"slices"
	"sort"

	"github.com/mhiro2/seedling/internal/errx"
)

// Waves returns the nodes grouped into dependency waves: the first wave holds
// the nodes with no dependencies, and every later wave the nodes whose
// dependencies all sit in earlier waves. Nodes of one wave never depend on
// each other, so the executor can insert each wave's records of one blueprint
// together.
//
// Within a wave, nodes of the same blueprint are adjacent, blueprints appear
// in the order their first node was planned, and nodes of one blueprint keep
// the order they were planned in: the roots of a batch in index order, and
// the children of a has-many relation in element order.
//
// Returns an error if a cycle is detected.
func (g *Graph) Waves() ([][]*Node, error) {
	// Kahn's algorithm, one frontier at a time. A node's in-degree is the
	// number of dependency edges it has; it joins the wave after the one in
	// which its last dependency was placed.
	inDegree := make(map[string]int, len(g.nodes))
	var frontier []*Node
	for _, n := range g.order {
		inDegree[n.ID] = len(n.dependencies)
		if len(n.dependencies) == 0 {
			frontier = append(frontier, n)
		}
	}

	var waves [][]*Node
	placed := 0
	for len(frontier) > 0 {
		wave := groupByBlueprint(frontier)
		waves = append(waves, wave)
		placed += len(wave)

		var next []*Node
		for _, n := range wave {
			for _, e := range n.dependents {
				child := e.Child
				inDegree[child.ID]--
				if inDegree[child.ID] == 0 {
					next = append(next, child)
				}
			}
		}
		frontier = next
	}

	if placed != len(g.nodes) {
		var cycleNodes []string
		for _, n := range g.order {
			if inDegree[n.ID] > 0 {
				cycleNodes = append(cycleNodes, n.ID)
			}
		}
		sort.Strings(cycleNodes)
		return nil, fmt.Errorf("topologically sort graph: %w", errx.CycleDetected(cycleNodes))
	}

	return waves, nil
}

// TopoSort returns the nodes in topological order (dependencies first): the
// waves of [Graph.Waves], one after another, which is the order the executor
// inserts in. Returns an error if a cycle is detected.
func (g *Graph) TopoSort() ([]*Node, error) {
	waves, err := g.Waves()
	if err != nil {
		return nil, err
	}
	return slices.Concat(waves...), nil
}

// groupByBlueprint orders the nodes of one wave by planning order, then makes
// the nodes of each blueprint adjacent, blueprints in the order their first
// node was planned.
func groupByBlueprint(nodes []*Node) []*Node {
	slices.SortFunc(nodes, func(a, b *Node) int { return a.seq - b.seq })
	rank := make(map[string]int)
	for _, n := range nodes {
		if _, ok := rank[n.BlueprintName]; !ok {
			rank[n.BlueprintName] = len(rank)
		}
	}
	slices.SortStableFunc(nodes, func(a, b *Node) int { return rank[a.BlueprintName] - rank[b.BlueprintName] })
	return nodes
}
