package seedling

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/mhiro2/seedling/internal/debug"
	"github.com/mhiro2/seedling/internal/errx"
	"github.com/mhiro2/seedling/internal/executor"
	"github.com/mhiro2/seedling/internal/graph"
)

// minCleanupTimeout is the floor for the cleanup budget. Tests run without a
// deadline (`go test -timeout 0`) get exactly this.
const minCleanupTimeout = 5 * time.Second

// CleanupOption configures a [Result.Cleanup] or [BatchResult.Cleanup] call.
type CleanupOption func(*cleanupConfig)

type cleanupConfig struct {
	timeout time.Duration
}

// WithCleanupTimeout caps how long Cleanup may spend deleting records. Use it
// when tearing down a large graph against a slow database, where the default
// budget derived from the test deadline is not what you want.
func WithCleanupTimeout(timeout time.Duration) CleanupOption {
	return func(cfg *cleanupConfig) {
		cfg.timeout = timeout
	}
}

// deleteFn holds a snapshot of a blueprint's delete functions captured at
// Result creation time. This prevents cleanup behavior from changing if
// the registry is reset or re-registered after the Result is created.
type deleteFn struct {
	fn    func(ctx context.Context, db, v any) error
	batch func(ctx context.Context, db any, vs []any) error
}

// Result holds all created nodes after insertion.
type Result[T any] struct {
	root          T
	nodes         map[string]executor.NodeResult
	graph         *graph.Graph
	registry      *Registry
	deleteFns     map[string]deleteFn // blueprint name → delete function snapshot
	cleanupValues map[string]any      // node ID → as-inserted value snapshot
}

// Root returns the root record that was inserted.
func (r Result[T]) Root() T {
	return r.root
}

// Node returns a named node from the dependency graph by blueprint name.
// If multiple nodes share the same blueprint name, the one with the
// lexicographically smallest node ID is returned. Planner-generated node IDs
// are opaque identifiers and must not be parsed by callers.
//
// To retrieve all nodes that match a given blueprint name, use [Result.Nodes].
func (r Result[T]) Node(name string) (NodeResult, bool) {
	return lookupNodeResult(r.nodes, name)
}

// Nodes returns all nodes that match the given blueprint name, sorted by
// node ID (lexicographic order). Returns nil if no nodes match.
func (r Result[T]) Nodes(name string) []NodeResult {
	return lookupNodeResults(r.nodes, name)
}

// MustNode returns a named node or panics.
func (r Result[T]) MustNode(name string) NodeResult {
	nr, ok := r.Node(name)
	if !ok {
		panic(fmt.Sprintf("seedling: node %q not found in result", name))
	}
	return nr
}

// All returns all nodes in the result as a map keyed by opaque node ID.
// This is useful for inspecting every record that was created during insertion.
func (r Result[T]) All() map[string]NodeResult {
	return cloneNodeResults(r.nodes)
}

// DebugString returns a human-readable tree of the execution result,
// showing each node's state (inserted/provided) and PK value.
func (r Result[T]) DebugString() string {
	return debugResultString(r.graph)
}

// Cleanup deletes all records that were inserted by seedling in reverse
// dependency order (children before parents). Records provided via [Use]
// are skipped because they were not created by seedling.
//
// Every blueprint whose records appear in the result must have a [Blueprint.Delete]
// function defined; otherwise Cleanup returns [ErrDeleteNotDefined].
//
// Cleanup is useful when transaction rollback is not available, such as when
// using testcontainers or external databases.
func (r Result[T]) Cleanup(tb testing.TB, db DBTX, opts ...CleanupOption) {
	tb.Helper()
	ctx, cancel := cleanupContext(tb, opts)
	defer cancel()

	if err := r.CleanupE(ctx, db); err != nil {
		tb.Fatal(err)
	}
}

// cleanupContext derives a context that stays active while test cleanup runs.
// tb.Context() is already canceled by the time t.Cleanup callbacks execute, so
// the deadline has to be rebuilt rather than inherited.
func cleanupContext(tb testing.TB, opts []CleanupOption) (context.Context, context.CancelFunc) {
	tb.Helper()
	return context.WithTimeout(testContext(tb), cleanupTimeout(tb, opts))
}

// cleanupTimeout resolves the cleanup budget. Without an explicit option it
// follows the test binary's own remaining deadline, so deleting a large graph
// row-by-row against a slow database is bounded by the same limit the test had
// rather than by an unrelated constant.
func cleanupTimeout(tb testing.TB, opts []CleanupOption) time.Duration {
	tb.Helper()

	var cfg cleanupConfig
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	if cfg.timeout > 0 {
		return cfg.timeout
	}
	return remainingDeadline(tb)
}

// remainingDeadline returns the time left before the test binary's deadline,
// never less than minCleanupTimeout. testing.TB does not declare Deadline, so
// it is probed on the concrete type.
func remainingDeadline(tb testing.TB) time.Duration {
	tb.Helper()

	deadliner, ok := tb.(interface{ Deadline() (time.Time, bool) })
	if !ok {
		return minCleanupTimeout
	}
	deadline, ok := deadliner.Deadline()
	if !ok {
		return minCleanupTimeout
	}
	if remaining := time.Until(deadline); remaining > minCleanupTimeout {
		return remaining
	}
	return minCleanupTimeout
}

// CleanupE deletes all records that were inserted by seedling in reverse
// dependency order (children before parents). Records provided via [Use]
// are skipped because they were not created by seedling.
//
// Every blueprint whose records appear in the result must have a [Blueprint.Delete]
// function defined; otherwise CleanupE returns [ErrDeleteNotDefined].
//
// Delete functions are captured at result creation time, so cleanup behavior
// is not affected by subsequent registry resets or re-registrations.
//
// CleanupE is fail-fast: it stops at the first delete error and returns it.
//
// Delete receives each record as it was when its Insert returned. Later
// inserts, and mutations to Root() or a NodeAs result of a pointer blueprint,
// do not change which rows cleanup removes.
func (r Result[T]) CleanupE(ctx context.Context, db DBTX) error {
	return cleanupResultGraph(ctx, r.graph, r.deleteFns, r.cleanupValues, db)
}

// snapshotDeleteFns captures the delete functions from the registry for all
// blueprint names present in the execution result. This ensures cleanup uses
// the delete functions that existed at result creation time.
func snapshotDeleteFns(reg *Registry, nodes map[string]executor.NodeResult) map[string]deleteFn {
	r := resolveRegistry(reg).reg
	r.mu.RLock()
	defer r.mu.RUnlock()

	fns := make(map[string]deleteFn, len(nodes))
	for _, nr := range nodes {
		if _, ok := fns[nr.Name]; ok {
			continue
		}
		def, exists := r.byName[nr.Name]
		if exists && def.canDelete() {
			fns[nr.Name] = deleteFn{fn: def.delete, batch: def.deleteBatch}
		}
	}
	return fns
}

// NodeResult holds the result of a single node.
type NodeResult struct {
	name  string
	value any
}

// BatchResult holds all created nodes after batch insertion. When execution
// fails partway through, roots contains only successfully completed roots in
// their original request order; dependency nodes that completed before the
// failure remain available through Node, Nodes, and All for cleanup.
type BatchResult[T any] struct {
	roots         []T
	rootIndices   []int
	rootIDs       []string
	nodes         map[string]executor.NodeResult
	graph         *graph.Graph
	registry      *Registry
	deleteFns     map[string]deleteFn // blueprint name → delete function snapshot
	cleanupValues map[string]any      // node ID → as-inserted value snapshot
}

// Len returns the number of successfully inserted root records represented by
// the result. For a partial result, this can be smaller than the requested count.
func (r BatchResult[T]) Len() int {
	return len(r.roots)
}

// Roots returns the inserted root records.
func (r BatchResult[T]) Roots() []T {
	return slices.Clone(r.roots)
}

// RootAt returns the successfully inserted root record at its original request
// index. It returns false when that root did not complete in a partial result.
func (r BatchResult[T]) RootAt(index int) (T, bool) {
	var zero T
	resultIndex := slices.Index(r.rootIndices, index)
	if resultIndex < 0 {
		return zero, false
	}
	return r.roots[resultIndex], true
}

// MustRootAt returns the inserted root record at index or panics.
func (r BatchResult[T]) MustRootAt(index int) T {
	root, ok := r.RootAt(index)
	if !ok {
		panic(fmt.Sprintf("seedling: root index %d is not present in result", index))
	}
	return root
}

// Node returns a named node from the full batch dependency graph by blueprint name.
// If multiple nodes share the same blueprint name, the one with the
// lexicographically smallest node ID is returned across all roots.
//
// For root-scoped lookups, use [BatchResult.NodeAt] or [BatchResult.NodesForRoot].
func (r BatchResult[T]) Node(name string) (NodeResult, bool) {
	return lookupNodeResult(r.nodes, name)
}

// Nodes returns all nodes that match the given blueprint name across the full batch.
func (r BatchResult[T]) Nodes(name string) []NodeResult {
	return lookupNodeResults(r.nodes, name)
}

// NodeAt returns the named node associated with the root at its original request
// index. Shared belongs-to dependencies are included when that root references
// them, together with the records planned under them, such as their has-many
// children. It returns false when the root did not complete in a partial result.
func (r BatchResult[T]) NodeAt(rootIndex int, name string) (NodeResult, bool) {
	return lookupNodeResult(r.nodesForRoot(rootIndex), name)
}

// NodesForRoot returns all named nodes associated with the root at its original
// request index, sorted by node ID. Shared belongs-to dependencies are included
// when that root references them, together with the records planned under them,
// such as their has-many children. It returns nil when the root did not complete
// in a partial result.
func (r BatchResult[T]) NodesForRoot(rootIndex int, name string) []NodeResult {
	return lookupNodeResults(r.nodesForRoot(rootIndex), name)
}

// MustNodeAt returns the named node associated with the root at index or panics.
func (r BatchResult[T]) MustNodeAt(rootIndex int, name string) NodeResult {
	nr, ok := r.NodeAt(rootIndex, name)
	if !ok {
		panic(fmt.Sprintf("seedling: node %q not found for root index %d", name, rootIndex))
	}
	return nr
}

// MustNode returns a named node or panics.
func (r BatchResult[T]) MustNode(name string) NodeResult {
	nr, ok := r.Node(name)
	if !ok {
		panic(fmt.Sprintf("seedling: node %q not found in result", name))
	}
	return nr
}

// All returns all nodes in the result as a map keyed by opaque node ID.
func (r BatchResult[T]) All() map[string]NodeResult {
	return cloneNodeResults(r.nodes)
}

// DebugString returns a human-readable tree of the execution result.
func (r BatchResult[T]) DebugString() string {
	return debugResultString(r.graph)
}

// Cleanup deletes all records that were inserted by seedling in reverse dependency order.
func (r BatchResult[T]) Cleanup(tb testing.TB, db DBTX, opts ...CleanupOption) {
	tb.Helper()
	ctx, cancel := cleanupContext(tb, opts)
	defer cancel()

	if err := r.CleanupE(ctx, db); err != nil {
		tb.Fatal(err)
	}
}

// CleanupE deletes all records that were inserted by seedling in reverse dependency order.
// CleanupE is fail-fast: it stops at the first delete error and returns it.
func (r BatchResult[T]) CleanupE(ctx context.Context, db DBTX) error {
	return cleanupResultGraph(ctx, r.graph, r.deleteFns, r.cleanupValues, db)
}

// Name returns the blueprint name of this node.
func (n NodeResult) Name() string {
	return n.name
}

// Value returns the inserted value.
func (n NodeResult) Value() any {
	return n.value
}

// NodeAs returns a named node cast to T.
func NodeAs[T any](lookup interface {
	Node(name string) (NodeResult, bool)
}, name string,
) (T, bool, error) {
	var zero T

	node, ok := lookup.Node(name)
	if !ok {
		return zero, false, nil
	}
	value, ok := node.value.(T)
	if !ok {
		return zero, true, fmt.Errorf("%w: node %q has value %T, want %s", ErrTypeMismatch, name, node.value, reflect.TypeFor[T]())
	}
	return value, true, nil
}

// MustNodeAs returns a named node cast to T or panics.
func MustNodeAs[T any](lookup interface {
	Node(name string) (NodeResult, bool)
}, name string,
) T {
	value, ok, err := NodeAs[T](lookup, name)
	if err != nil {
		panic(err)
	}
	if !ok {
		panic(fmt.Sprintf("seedling: node %q not found in result", name))
	}
	return value
}

// NodesAs returns all named nodes cast to T.
func NodesAs[T any](lookup interface {
	Nodes(name string) []NodeResult
}, name string,
) ([]T, error) {
	nodes := lookup.Nodes(name)
	if len(nodes) == 0 {
		return nil, nil
	}

	values := make([]T, len(nodes))
	for i, node := range nodes {
		value, ok := node.value.(T)
		if !ok {
			return nil, fmt.Errorf("%w: node %q at index %d has value %T, want %s", ErrTypeMismatch, name, i, node.value, reflect.TypeFor[T]())
		}
		values[i] = value
	}
	return values, nil
}

func lookupNodeResult(nodes map[string]executor.NodeResult, name string) (NodeResult, bool) {
	var matchIDs []string
	for id, nr := range nodes {
		if nr.Name == name {
			matchIDs = append(matchIDs, id)
		}
	}
	if len(matchIDs) == 0 {
		return NodeResult{}, false
	}

	sort.Strings(matchIDs)
	nr := nodes[matchIDs[0]]
	return NodeResult{name: nr.Name, value: nr.Value}, true
}

func lookupNodeResults(nodes map[string]executor.NodeResult, name string) []NodeResult {
	var matchIDs []string
	for id, nr := range nodes {
		if nr.Name == name {
			matchIDs = append(matchIDs, id)
		}
	}
	if len(matchIDs) == 0 {
		return nil
	}

	sort.Strings(matchIDs)
	results := make([]NodeResult, len(matchIDs))
	for i, id := range matchIDs {
		nr := nodes[id]
		results[i] = NodeResult{name: nr.Name, value: nr.Value}
	}
	return results
}

func cloneNodeResults(nodes map[string]executor.NodeResult) map[string]NodeResult {
	all := make(map[string]NodeResult, len(nodes))
	for id, nr := range nodes {
		all[id] = NodeResult{name: nr.Name, value: nr.Value}
	}
	return all
}

func debugResultString(g *graph.Graph) string {
	return debug.ResultString(g)
}

func emptyBatchResult[T any]() BatchResult[T] {
	return BatchResult[T]{
		roots:       []T{},
		rootIndices: []int{},
		rootIDs:     []string{},
	}
}

// nodesForRoot selects the nodes the root at rootIndex would have produced on
// its own: everything planned under the root, every belongs-to parent those
// nodes reference, including shared ones, and everything planned under such a
// shared parent, like its has-many children. Nodes planned under another root
// are never reached, because they are neither parents of this root's nodes nor
// planned under them.
func (r BatchResult[T]) nodesForRoot(rootIndex int) map[string]executor.NodeResult {
	rootID, ok := r.rootNodeID(rootIndex)
	if !ok {
		return nil
	}

	selected := make(map[string]struct{})
	var pending []string
	selectID := func(id string) {
		if _, exists := selected[id]; exists {
			return
		}
		selected[id] = struct{}{}
		pending = append(pending, id)
	}

	for id := range r.nodes {
		if id == rootID || strings.HasPrefix(id, rootID+".") {
			selectID(id)
		}
	}

	if r.graph == nil {
		return selectNodeResults(r.nodes, selected)
	}

	for len(pending) > 0 {
		last := len(pending) - 1
		id := pending[last]
		pending = pending[:last]

		node := r.graph.Node(id)
		if node == nil {
			continue
		}

		for _, edge := range node.Dependencies() {
			selectID(edge.Parent.ID)
		}
		// A dependent is planned under this node when its ID extends this
		// node's ID, as has-many children and many-to-many join records do.
		// Other dependents, like the roots sharing a parent, are left out.
		for _, edge := range node.Dependents() {
			if strings.HasPrefix(edge.Child.ID, id+".") {
				selectID(edge.Child.ID)
			}
		}
	}

	return selectNodeResults(r.nodes, selected)
}

func selectNodeResults(nodes map[string]executor.NodeResult, selected map[string]struct{}) map[string]executor.NodeResult {
	scoped := make(map[string]executor.NodeResult, len(selected))
	for id := range selected {
		nr, ok := nodes[id]
		if !ok {
			continue
		}
		scoped[id] = nr
	}
	return scoped
}

func (r BatchResult[T]) rootNodeID(rootIndex int) (string, bool) {
	if rootIndex < 0 || rootIndex >= len(r.rootIDs) {
		return "", false
	}
	if slices.Index(r.rootIndices, rootIndex) < 0 {
		return "", false
	}
	return r.rootIDs[rootIndex], true
}

// cleanupResultGraph deletes the inserted nodes of g and flushes db.
func cleanupResultGraph(ctx context.Context, g *graph.Graph, deleteFns map[string]deleteFn, values map[string]any, db DBTX) error {
	if g == nil {
		return nil
	}
	_, err := deleteGraph(ctx, g, deleteFns, values, nil, db)
	return errors.Join(err, flushDeletes(ctx, db))
}

// flushDeletes sends the deletes deferred on db. A failure means that none of
// them ran.
func flushDeletes(ctx context.Context, db DBTX) error {
	if err := executor.Flush(ctx, db); err != nil {
		return fmt.Errorf("cleanup: %w: %w", errx.ErrDeleteFailed, err)
	}
	return nil
}

// deleteGraph deletes the inserted nodes of g, children first: wave by wave in
// reverse, the nodes of one blueprint in a wave together through DeleteBatch
// when the blueprint has it. Nodes in deleted are skipped. It returns the
// nodes it deleted, also when it stops at an error; on a [Flusher] their
// deletes count only once a flush succeeded.
func deleteGraph(ctx context.Context, g *graph.Graph, deleteFns map[string]deleteFn, values map[string]any, deleted map[string]bool, db DBTX) ([]*graph.Node, error) {
	waves, err := g.Waves()
	if err != nil {
		return nil, fmt.Errorf("sort cleanup graph: %w", err)
	}

	// Check every blueprint in the graph for a Delete callback before touching
	// the database, so a missing callback on a parent never leaves its
	// already-deleted children behind as a half-finished cleanup. Waves are
	// taken last to first, and each wave's runs of one blueprint stay
	// together.
	var runs [][]*graph.Node
	for _, wave := range slices.Backward(waves) {
		runsBefore := len(runs) // runs of earlier-deleted waves never take this wave's nodes
		for _, node := range slices.Backward(wave) {
			if node.IsProvided || deleted[node.ID] {
				continue
			}
			if df, ok := deleteFns[node.BlueprintName]; !ok || (df.fn == nil && df.batch == nil) {
				return nil, fmt.Errorf("cleanup blueprint %q: %w", node.BlueprintName, errx.DeleteNotDefined(node.BlueprintName))
			}
			if last := len(runs) - 1; last >= runsBefore && runs[last][0].BlueprintName == node.BlueprintName {
				runs[last] = append(runs[last], node)
				continue
			}
			runs = append(runs, []*graph.Node{node})
		}
	}

	var done []*graph.Node
	for _, run := range runs {
		n, err := deleteRun(ctx, run, deleteFns, values, db)
		done = append(done, run[:n]...)
		if err != nil {
			return done, err
		}
	}
	return done, nil
}

// deleteRun deletes a run of nodes of one blueprint, none of which depends on
// another: in one DeleteBatch call when the blueprint has it, unless the run
// holds a single node, the blueprint also has Delete, and db is not a
// [Flusher], on which only DeleteBatch can queue its statement. It returns how many
// leading nodes of the run were deleted: none for a failed DeleteBatch call,
// those before the failing one for Delete.
func deleteRun(ctx context.Context, run []*graph.Node, deleteFns map[string]deleteFn, values map[string]any, db DBTX) (int, error) {
	name := run[0].BlueprintName
	df := deleteFns[name]
	vs := make([]any, len(run))
	for i, node := range run {
		value, ok := values[node.ID]
		if !ok {
			value = node.Value
		}
		vs[i] = value
	}

	if df.batch != nil && (len(run) > 1 || df.fn == nil || executor.Defers(db)) {
		if err := df.batch(ctx, db, vs); err != nil {
			return 0, fmt.Errorf("cleanup blueprint %q: %w", name, errx.DeleteFailed(name, err))
		}
		return len(run), nil
	}
	for i, v := range vs {
		if err := df.fn(ctx, db, v); err != nil {
			return i, fmt.Errorf("cleanup blueprint %q: %w", name, errx.DeleteFailed(name, err))
		}
	}
	return len(run), nil
}
