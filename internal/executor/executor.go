package executor

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"reflect"
	"slices"

	"github.com/mhiro2/seedling/internal/clone"
	"github.com/mhiro2/seedling/internal/errx"
	"github.com/mhiro2/seedling/internal/field"
	"github.com/mhiro2/seedling/internal/graph"
	"github.com/mhiro2/seedling/internal/planner"
)

// Result holds the inserted nodes after execution.
type Result struct {
	Root  any
	Nodes map[string]NodeResult
	Graph *graph.Graph
	// Inserted holds a copy of each inserted node's value, taken as soon as its
	// Insert returned. Later inserts and callers can mutate the live values,
	// for example through a pointer blueprint, so cleanup deletes from these.
	// Provided nodes are not inserted and have no entry.
	Inserted map[string]any
}

// NodeResult holds the result of a single inserted node.
type NodeResult struct {
	Name  string
	Value any
}

// InsertFunc is the type-erased insert function stored in BlueprintDef.
type InsertFunc = func(ctx context.Context, db, v any) (any, error)

// BlueprintLookup resolves blueprint definitions by name.
type BlueprintLookup interface {
	LookupByName(name string) (*planner.BlueprintDef, error)
}

// LogEntry holds information about a single insert operation.
type LogEntry struct {
	Step       int
	Blueprint  string
	Table      string
	Provided   bool
	FKBindings []FKBinding
}

// FKBinding describes a single FK assignment made before an insert.
type FKBinding struct {
	ChildField      string
	ParentBlueprint string
	ParentTable     string
	ParentField     string
	Value           any
}

// Execute inserts all nodes wave by wave, assigning referenced parent fields
// to child FKs. Each wave holds the nodes whose dependencies were inserted by
// earlier waves (see [graph.Graph.Waves]); within a wave, the nodes of a
// blueprint with an InsertBatch callback go to it in one call, and the nodes
// of any other blueprint to Insert one at a time.
//
// If execution fails after one or more nodes have succeeded, the returned
// Result contains those nodes so the caller can clean them up. A failed
// InsertBatch call completes none of its nodes. When db is a Flusher, it is
// flushed once after the last callback, also after a failure; a failed flush
// fails the execution and keeps no node, since the result cannot tell which
// statements were written. If logFn is non-nil, it is called for each node in
// execution order.
func Execute(ctx context.Context, db any, g *graph.Graph, lookup BlueprintLookup, logFn func(LogEntry)) (*Result, error) {
	result := &Result{
		Nodes:    make(map[string]NodeResult),
		Inserted: make(map[string]any),
	}
	if g == nil {
		return finalizeResult(result, nil, false), fmt.Errorf("execute graph: %w: graph must not be nil", errx.ErrInvalidOption)
	}

	waves, err := g.Waves()
	if err != nil {
		return finalizeResult(result, g, false), fmt.Errorf("topologically sort graph: %w", err)
	}

	blueprints, err := preflight(ctx, slices.Concat(waves...), lookup)
	if err != nil {
		return finalizeResult(result, g, false), err
	}

	x := &execution{db: db, result: result, blueprints: blueprints, logFn: logFn}
	err = x.insertWaves(ctx, waves)
	if flushErr := Flush(ctx, db); flushErr != nil {
		// Which statements reached the database is unknown, and a record
		// whose deferred insert failed may carry the key of a row that
		// already existed, so no record is kept for cleanup.
		clear(result.Nodes)
		clear(result.Inserted)
		err = errors.Join(err, fmt.Errorf("%w: %w", errx.ErrInsertFailed, flushErr))
	}
	if err != nil {
		return finalizeResult(result, g, false), err
	}
	return finalizeResult(result, g, true), nil
}

// Flusher is a database handle that defers the statements callbacks queue on
// it until Flush.
type Flusher interface {
	Flush(ctx context.Context) error
}

// Defers reports whether db is a Flusher.
func Defers(db any) bool {
	_, ok := db.(Flusher)
	return ok
}

// Flush sends the statements deferred on db when db is a Flusher.
func Flush(ctx context.Context, db any) error {
	f, ok := db.(Flusher)
	if !ok {
		return nil
	}
	if err := f.Flush(ctx); err != nil {
		return fmt.Errorf("flush deferred statements: %w", err)
	}
	return nil
}

func (x *execution) insertWaves(ctx context.Context, waves [][]*graph.Node) error {
	for _, wave := range waves {
		for run := range blueprintRuns(wave) {
			if err := x.insertRun(ctx, run); err != nil {
				return err
			}
		}
	}
	return nil
}

// execution is the state of one Execute call.
type execution struct {
	db         any
	result     *Result
	blueprints map[string]*planner.BlueprintDef // node ID → blueprint
	logFn      func(LogEntry)
	step       int
}

// blueprintRuns yields the runs of adjacent nodes of one wave that share a
// blueprint.
func blueprintRuns(wave []*graph.Node) iter.Seq[[]*graph.Node] {
	return func(yield func([]*graph.Node) bool) {
		for start := 0; start < len(wave); {
			end := start + 1
			for end < len(wave) && wave[end].BlueprintName == wave[start].BlueprintName {
				end++
			}
			if !yield(wave[start:end]) {
				return
			}
			start = end
		}
	}
}

// insertRun inserts a run of nodes of one blueprint, none of which depends on
// another. A blueprint with InsertBatch receives every node to insert in one
// call, unless it is a single node, the blueprint also has Insert, and db does
// not defer statements: on a [Flusher] only InsertBatch can queue its
// statement, while Insert would send what is queued to read its row.
func (x *execution) insertRun(ctx context.Context, run []*graph.Node) error {
	bp := x.blueprints[run[0].ID]
	inserts := 0
	for _, node := range run {
		if !node.IsProvided {
			inserts++
		}
	}
	batch := bp.InsertBatch != nil && (inserts > 1 || bp.Insert == nil || Defers(x.db))

	pending := make([]*graph.Node, 0, inserts)
	for _, node := range run {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("execute graph: %w", err)
		}
		if err := x.bind(node); err != nil {
			return err
		}
		switch {
		case node.IsProvided:
			x.complete(node)
		case batch:
			pending = append(pending, node)
		default:
			inserted, err := bp.Insert(ctx, x.db, node.Value)
			if err == nil {
				err = checkInserted(bp, inserted)
			}
			if err != nil {
				return fmt.Errorf("insert node %q: %w", node.ID, errx.InsertFailed(node.BlueprintName, []string{node.Path()}, err))
			}
			x.record(node, inserted)
		}
	}
	if len(pending) == 0 {
		return nil
	}

	values := make([]any, len(pending))
	paths := make([]string, len(pending))
	for i, node := range pending {
		values[i] = node.Value
		paths[i] = node.Path()
	}
	inserted, err := bp.InsertBatch(ctx, x.db, values)
	if err == nil && len(inserted) != len(pending) {
		err = fmt.Errorf("%w: insert batch returned %d values for %d records", errx.ErrInvalidOption, len(inserted), len(pending))
	}
	for i := 0; err == nil && i < len(inserted); i++ {
		err = checkInserted(bp, inserted[i])
	}
	if err != nil {
		return fmt.Errorf("insert batch of %d %q nodes: %w", len(pending), bp.Name, errx.InsertFailed(bp.Name, paths, err))
	}
	for i, node := range pending {
		x.record(node, inserted[i])
	}
	return nil
}

// bind assigns the node's FK fields from its parents and logs the step.
func (x *execution) bind(node *graph.Node) error {
	// Collect FK bindings for logging before assignment.
	var bindings []FKBinding
	if x.logFn != nil {
		bindings = collectFKBindings(node)
	}

	if err := assignFKs(node); err != nil {
		return fmt.Errorf("assign foreign keys for node %q: %w", node.ID, err)
	}

	if x.logFn == nil {
		return nil
	}
	// Fill in actual FK values after assignment.
	for j := range bindings {
		if pkVal, err := field.GetField(node.Value, bindings[j].ChildField); err == nil {
			bindings[j].Value = pkVal
		}
	}
	x.step++
	x.logFn(LogEntry{
		Step:       x.step,
		Blueprint:  node.BlueprintName,
		Table:      node.Table,
		Provided:   node.IsProvided,
		FKBindings: bindings,
	})
	return nil
}

// record stores the value an Insert or InsertBatch callback returned for node.
func (x *execution) record(node *graph.Node, inserted any) {
	node.Value = inserted
	x.result.Inserted[node.ID] = clone.Value(inserted)
	x.complete(node)
}

// complete marks node as executed in the result.
func (x *execution) complete(node *graph.Node) {
	x.result.Nodes[node.ID] = NodeResult{
		Name:  node.BlueprintName,
		Value: node.Value,
	}
}

// checkInserted validates one value an insert callback returned.
func checkInserted(bp *planner.BlueprintDef, inserted any) error {
	if isNilValue(inserted) {
		return errors.New("insert returned a nil value")
	}
	if bp.ModelType != nil && reflect.TypeOf(inserted) != bp.ModelType {
		return fmt.Errorf("%w: insert returned %T, want %s", errx.ErrTypeMismatch, inserted, bp.ModelType)
	}
	return nil
}

// preflight resolves every blueprint and validates all static value and FK
// bindings before the first Insert callback can create a database side effect.
func preflight(ctx context.Context, order []*graph.Node, lookup BlueprintLookup) (map[string]*planner.BlueprintDef, error) {
	blueprints := make(map[string]*planner.BlueprintDef, len(order))

	for _, node := range order {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("execute graph: %w", err)
		}
		if node == nil {
			return nil, fmt.Errorf("execute graph: %w: graph contains a nil node", errx.ErrInvalidOption)
		}
		// Planner-built nodes carry a struct or a non-nil pointer to one, but a
		// graph.Node assembled externally may violate that invariant. Reject nil
		// values before the reflection and typed callback paths can panic.
		if isNilValue(node.Value) {
			return nil, fmt.Errorf("execute node %q: node value must not be nil", node.ID)
		}

		bp, err := lookup.LookupByName(node.BlueprintName)
		if err != nil {
			return nil, fmt.Errorf("lookup blueprint %q: %w", node.BlueprintName, err)
		}
		if bp == nil {
			return nil, fmt.Errorf("lookup blueprint %q: %w: lookup returned nil", node.BlueprintName, errx.ErrInvalidOption)
		}
		if bp.ModelType != nil && reflect.TypeOf(node.Value) != bp.ModelType {
			return nil, fmt.Errorf("%w: node %q has value %T, want %s", errx.ErrTypeMismatch, node.ID, node.Value, bp.ModelType)
		}
		if !node.IsProvided && bp.Insert == nil && bp.InsertBatch == nil {
			return nil, fmt.Errorf("execute node %q: %w: blueprint %q has no Insert or InsertBatch function", node.ID, errx.ErrInvalidOption, node.BlueprintName)
		}
		blueprints[node.ID] = bp
	}

	for _, node := range order {
		if err := validateFKBindings(node); err != nil {
			return nil, fmt.Errorf("validate foreign keys for node %q: %w", node.ID, err)
		}
	}

	return blueprints, nil
}

// validateFKBindings checks every FK binding on a node before any insert runs.
// Parent fields are matched by type only, because a parent's Insert callback has
// not run yet and may still allocate the embedded struct that holds the
// referenced field.
func validateFKBindings(node *graph.Node) error {
	for _, edge := range node.Dependencies() {
		parent := edge.Parent
		parentType := reflect.TypeOf(parent.Value)
		for _, binding := range edge.Bindings {
			if err := field.CanBind(parentType, binding.ParentField, node.Value, binding.ChildField, binding.Convert); err != nil {
				return fmt.Errorf("bind parent %q field %q to node %q field %q: %w",
					parent.ID, binding.ParentField, node.ID, binding.ChildField, err)
			}
		}
	}
	return nil
}

func finalizeResult(result *Result, g *graph.Graph, complete bool) *Result {
	if g == nil {
		result.Graph = graph.New()
		return result
	}

	if root := g.Root(); root != nil {
		if insertedRoot, ok := result.Nodes[root.ID]; ok {
			result.Root = insertedRoot.Value
		}
	}

	if complete {
		result.Graph = g
		return result
	}

	result.Graph = resultGraph(g, result.Nodes)
	return result
}

// resultGraph snapshots only nodes that completed successfully. Cleanup can
// therefore traverse a partial result without attempting to delete the failed
// node or any nodes that execution never reached.
func resultGraph(g *graph.Graph, results map[string]NodeResult) *graph.Graph {
	partial := graph.New()
	if len(results) == 0 {
		return partial
	}

	// Copy in the order the nodes were planned, so the partial graph sorts
	// and cleans up in the same order as the full one.
	nodes := g.Nodes()

	copied := make(map[string]*graph.Node, len(results))
	addNode := func(node *graph.Node) {
		if _, exists := copied[node.ID]; exists {
			return
		}
		nodeResult, ok := results[node.ID]
		if !ok {
			return
		}
		clonedNode := &graph.Node{
			ID:            node.ID,
			BlueprintName: node.BlueprintName,
			Table:         node.Table,
			Value:         nodeResult.Value,
			IsProvided:    node.IsProvided,
			PKField:       node.PKField,
			PKFields:      append([]string(nil), node.PKFields...),
			SetFields:     append([]string(nil), node.SetFields...),
		}
		partial.AddNode(clonedNode)
		copied[node.ID] = clonedNode
	}

	for _, node := range nodes {
		addNode(node)
	}

	// AddNode treats whichever node landed first as the root, which for a
	// partial result is an arbitrary survivor. Restore the real root, or clear
	// it when the root itself never completed.
	partial.SetRoot(nil)
	if root := g.Root(); root != nil {
		partial.SetRoot(copied[root.ID])
	}

	for _, child := range nodes {
		copiedChild, ok := copied[child.ID]
		if !ok {
			continue
		}
		for _, edge := range child.Dependencies() {
			copiedParent, ok := copied[edge.Parent.ID]
			if !ok {
				continue
			}
			partial.AddEdgeBindings(copiedParent, copiedChild, edge.Bindings)
		}
	}

	return partial
}

// collectFKBindings gathers FK binding metadata from a node's dependency edges.
func collectFKBindings(node *graph.Node) []FKBinding {
	var bindings []FKBinding
	for _, edge := range node.Dependencies() {
		for _, b := range edge.Bindings {
			bindings = append(bindings, FKBinding{
				ChildField:      b.ChildField,
				ParentBlueprint: edge.Parent.BlueprintName,
				ParentTable:     edge.Parent.Table,
				ParentField:     b.ParentField,
			})
		}
	}
	return bindings
}

// assignFKs sets FK fields on the node based on its parent edges.
//
// Value nodes use a single allocation to materialize an addressable struct.
// Pointer nodes are already addressable and are mutated in place. The copy
// goes through [field.Copy], which uses cached field-index paths and avoids
// boxing the PK through `any` once per binding.
func assignFKs(node *graph.Node) error {
	deps := node.Dependencies()
	if len(deps) == 0 {
		return nil
	}

	value := reflect.ValueOf(node.Value)
	target := node.Value
	if value.Kind() != reflect.Pointer {
		ptr := reflect.New(value.Type())
		ptr.Elem().Set(value)
		target = ptr.Interface()
	}

	for _, edge := range deps {
		parent := edge.Parent
		for _, binding := range edge.Bindings {
			if err := field.Copy(parent.Value, binding.ParentField, target, binding.ChildField, binding.Convert); err != nil {
				return fmt.Errorf("bind parent %q field %q to node %q field %q: %w",
					parent.ID, binding.ParentField, node.ID, binding.ChildField, err)
			}
		}
	}
	if value.Kind() != reflect.Pointer {
		node.Value = reflect.ValueOf(target).Elem().Interface()
	}
	return nil
}

// isNilValue reports whether value is a nil interface or a nil pointer.
func isNilValue(value any) bool {
	if value == nil {
		return true
	}
	rv := reflect.ValueOf(value)
	return rv.Kind() == reflect.Pointer && rv.IsNil()
}
