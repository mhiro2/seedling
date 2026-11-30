package seedling

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"

	"github.com/mhiro2/seedling/internal/errx"
	"github.com/mhiro2/seedling/internal/field"
)

type relationDef struct {
	name             string
	kind             RelationKind
	localFields      []string
	refFields        []string
	refBlueprint     string
	throughBlueprint string
	remoteFields     []string
	required         bool
	count            int
	when             func(any) (bool, error)
	convert          map[string]*field.Converter
}

// blueprintDef is a type-erased wrapper around Blueprint[T].
type blueprintDef struct {
	name        string
	table       string
	pkFields    []string
	relations   []relationDef
	traits      map[string][]Option
	defaults    func(*Scope) any
	insert      func(ctx context.Context, db, v any) (any, error)
	insertBatch func(ctx context.Context, db any, vs []any) ([]any, error)
	delete      func(ctx context.Context, db, v any) error
	deleteBatch func(ctx context.Context, db any, vs []any) error
	modelType   reflect.Type
}

// Registry stores registered blueprints independently from the package default registry.
// A registry enforces a 1:1 mapping between a Go type and a blueprint name.
// If you need multiple blueprints for similar shapes, define distinct Go types.
type Registry struct {
	reg *registry
}

var defaultRegistry = NewRegistry()

type registry struct {
	mu     sync.RWMutex
	byName map[string]*blueprintDef
	byType map[reflect.Type]*blueprintDef
}

func newRegistry() *registry {
	return &registry{
		byName: make(map[string]*blueprintDef),
		byType: make(map[reflect.Type]*blueprintDef),
	}
}

// NewRegistry creates an isolated blueprint registry.
func NewRegistry() *Registry {
	return &Registry{reg: newRegistry()}
}

// Register registers a blueprint in the package default registry.
func Register[T any](bp Blueprint[T]) error {
	return RegisterTo(defaultRegistry, bp)
}

// MustRegister registers a blueprint in the package default registry and panics on error.
func MustRegister[T any](bp Blueprint[T]) {
	MustRegisterTo(defaultRegistry, bp)
}

// RegisterTo registers a blueprint in the provided registry.
// Each Go type can be registered at most once per registry.
func RegisterTo[T any](dst *Registry, bp Blueprint[T]) error {
	return registerTyped[T](resolveRegistry(dst).reg, bp)
}

// MustRegisterTo registers a blueprint in the provided registry and panics on error.
func MustRegisterTo[T any](dst *Registry, bp Blueprint[T]) {
	if err := RegisterTo(dst, bp); err != nil {
		panic(err)
	}
}

// ResetRegistry clears all blueprints from the package default registry.
//
// Intended exclusively for test teardown. Reset must not be invoked while any
// other goroutine is calling Insert, InsertMany, Plan, BuildE, Cleanup, or any
// other registry-backed operation: replacing the underlying map mid-flight
// produces stale blueprintDef references inside in-flight Plan / Result objects
// and the contract of [Result.Cleanup] then becomes undefined.
func ResetRegistry() {
	defaultRegistry.Reset()
}

// Reset clears all blueprints from the registry.
//
// Intended exclusively for test teardown. Reset must not be invoked while any
// other goroutine is calling Insert, InsertMany, Plan, BuildE, Cleanup, or any
// other registry-backed operation: replacing the underlying map mid-flight
// produces stale blueprintDef references inside in-flight Plan / Result objects
// and the contract of [Result.Cleanup] then becomes undefined.
func (r *Registry) Reset() {
	reg := resolveRegistry(r).reg
	reg.mu.Lock()
	defer reg.mu.Unlock()
	reg.byName = make(map[string]*blueprintDef)
	reg.byType = make(map[reflect.Type]*blueprintDef)
}

func registerTyped[T any](r *registry, bp Blueprint[T]) error {
	if bp.Name == "" {
		return fmt.Errorf("%w: blueprint Name must not be empty", errx.ErrInvalidOption)
	}
	if bp.Insert == nil && bp.InsertBatch == nil {
		return fmt.Errorf("%w: blueprint %q must have an Insert or InsertBatch function", errx.ErrInvalidOption, bp.Name)
	}

	modelType := reflect.TypeFor[T]()
	if modelType.Kind() == reflect.Interface {
		return fmt.Errorf("%w: blueprint %q uses interface type %s; register a concrete struct type", errx.ErrInvalidOption, bp.Name, modelType)
	}
	if modelType.Kind() != reflect.Struct {
		if modelType.Kind() != reflect.Pointer {
			return fmt.Errorf("%w: blueprint %q uses unsupported model type %s; blueprints must use a struct or an unnamed pointer directly to a struct", errx.ErrInvalidOption, bp.Name, modelType)
		}
		if modelType.Name() != "" || modelType.Elem().Kind() != reflect.Struct {
			return fmt.Errorf("%w: blueprint %q uses unsupported pointer type %s; pointer blueprints must use an unnamed pointer directly to a struct (e.g. Blueprint[*User])", errx.ErrInvalidOption, bp.Name, modelType)
		}
	}

	// Relation names address options and form part of graph identity, so they
	// must be present and unique within their blueprint.
	relationNames := make(map[string]struct{}, len(bp.Relations))
	for _, rel := range bp.Relations {
		if rel.Name == "" {
			return fmt.Errorf("%w: blueprint %q has a relation with an empty Name", errx.ErrInvalidOption, bp.Name)
		}
		if _, exists := relationNames[rel.Name]; exists {
			return fmt.Errorf("%w: blueprint %q has duplicate relation name %q", errx.ErrInvalidOption, bp.Name, rel.Name)
		}
		relationNames[rel.Name] = struct{}{}

		// Count is the number of HasMany/ManyToMany children to create. A
		// negative value is meaningless (zero creates none), so reject it at
		// the source.
		if rel.Count < 0 {
			return fmt.Errorf("%w: blueprint %q relation %q has negative Count %d", errx.ErrInvalidOption, bp.Name, rel.Name, rel.Count)
		}
		if err := validateRelationConverters(rel); err != nil {
			return fmt.Errorf("%w: blueprint %q relation %q: %w", errx.ErrInvalidOption, bp.Name, rel.Name, err)
		}
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.byName[bp.Name]; exists {
		return fmt.Errorf("register blueprint %q: %w", bp.Name, errx.DuplicateBlueprint(bp.Name))
	}

	if _, exists := r.byType[modelType]; exists {
		return fmt.Errorf("%w: Go type %v is already registered under a different blueprint name; define a distinct Go type to register another blueprint", errx.ErrDuplicateBlueprint, modelType)
	}

	var insertFn func(ctx context.Context, db, v any) (any, error)
	if bp.Insert != nil {
		insertFn = func(ctx context.Context, db, v any) (any, error) {
			return bp.Insert(ctx, db, v.(T))
		}
	}
	var insertBatchFn func(ctx context.Context, db any, vs []any) ([]any, error)
	if bp.InsertBatch != nil {
		insertBatchFn = func(ctx context.Context, db any, vs []any) ([]any, error) {
			inserted, err := bp.InsertBatch(ctx, db, typedValues[T](vs))
			if err != nil {
				return nil, err
			}
			out := make([]any, len(inserted))
			for i, v := range inserted {
				out[i] = v
			}
			return out, nil
		}
	}

	var deleteFn func(ctx context.Context, db, v any) error
	if bp.Delete != nil {
		deleteFn = func(ctx context.Context, db, v any) error {
			return bp.Delete(ctx, db, v.(T))
		}
	}
	var deleteBatchFn func(ctx context.Context, db any, vs []any) error
	if bp.DeleteBatch != nil {
		deleteBatchFn = func(ctx context.Context, db any, vs []any) error {
			return bp.DeleteBatch(ctx, db, typedValues[T](vs))
		}
	}

	// Copy the trait table so later mutations of the caller's map or option
	// slices cannot change what a registered trait expands to.
	traits := make(map[string][]Option, len(bp.Traits))
	for name, opts := range bp.Traits {
		traits[name] = cloneOptions(opts)
	}

	def := &blueprintDef{
		name:      bp.Name,
		table:     bp.Table,
		pkFields:  normalizeFields(bp.PKField, bp.PKFields),
		relations: normalizeRelations(bp.Relations),
		traits:    traits,
		modelType: modelType,
		defaults: func(scope *Scope) any {
			if bp.Defaults != nil {
				return bp.Defaults(scope)
			}
			if modelType.Kind() == reflect.Pointer {
				return reflect.New(modelType.Elem()).Interface()
			}
			var z T
			return z
		},
		insert:      insertFn,
		insertBatch: insertBatchFn,
		delete:      deleteFn,
		deleteBatch: deleteBatchFn,
	}

	r.byName[bp.Name] = def
	r.byType[modelType] = def
	return nil
}

// typedValues converts the type-erased values of a batch callback to T.
func typedValues[T any](vs []any) []T {
	typed := make([]T, len(vs))
	for i, v := range vs {
		typed[i] = v.(T)
	}
	return typed
}

// canDelete reports whether the blueprint can delete its records.
func (d *blueprintDef) canDelete() bool {
	return d.delete != nil || d.deleteBatch != nil
}

func resolveRegistry(r *Registry) *Registry {
	if r == nil {
		return defaultRegistry
	}
	return r
}

func normalizeFields(single string, multi []string) []string {
	if len(multi) > 0 {
		out := make([]string, 0, len(multi))
		for _, field := range multi {
			if field == "" {
				continue
			}
			out = append(out, field)
		}
		if len(out) > 0 {
			return out
		}
	}
	if single == "" {
		return nil
	}
	return []string{single}
}

func normalizeRelations(rels []Relation) []relationDef {
	if len(rels) == 0 {
		return nil
	}

	out := make([]relationDef, len(rels))
	for i, rel := range rels {
		out[i] = relationDef{
			name:             rel.Name,
			kind:             rel.Kind,
			localFields:      normalizeFields(rel.LocalField, rel.LocalFields),
			refFields:        normalizeFields(rel.RefField, rel.RefFields),
			refBlueprint:     rel.RefBlueprint,
			throughBlueprint: rel.ThroughBlueprint,
			remoteFields:     normalizeFields(rel.RemoteField, rel.RemoteFields),
			required:         relationRequired(rel),
			count:            rel.Count,
			when:             rel.When,
			convert:          relationConverters(rel.Convert),
		}
	}
	return out
}

// validateRelationConverters rejects a converter that is unset or keyed by a
// field the relation never assigns, so a misspelled FK field name cannot leave
// the converter silently unused.
func validateRelationConverters(rel Relation) error {
	fields := normalizeFields(rel.LocalField, rel.LocalFields)
	if rel.Kind == ManyToMany {
		fields = append(fields, normalizeFields(rel.RemoteField, rel.RemoteFields)...)
	}
	for _, name := range slices.Sorted(maps.Keys(rel.Convert)) {
		if rel.Convert[name].conv == nil {
			return fmt.Errorf("converter for FK field %q is not set; build it with ConvertFK", name)
		}
		if !slices.Contains(fields, name) {
			return fmt.Errorf("converter key %q names no FK field of the relation (FK fields: %s)", name, strings.Join(fields, ", "))
		}
	}
	return nil
}

func relationConverters(convert map[string]FKConverter) map[string]*field.Converter {
	if len(convert) == 0 {
		return nil
	}
	out := make(map[string]*field.Converter, len(convert))
	for name, c := range convert {
		out[name] = c.conv
	}
	return out
}

func relationRequired(rel Relation) bool {
	return !rel.Optional
}

func cloneStrings(fields []string) []string {
	if len(fields) == 0 {
		return nil
	}
	out := make([]string, len(fields))
	copy(out, fields)
	return out
}

func firstField(fields []string) string {
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

func (r *registry) lookupByName(name string) (*blueprintDef, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	def, ok := r.byName[name]
	if !ok {
		return nil, fmt.Errorf("lookup blueprint %q: %w", name, errx.BlueprintNotFound(name))
	}
	return def, nil
}

func (r *registry) lookupByType(t reflect.Type) (*blueprintDef, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	def, ok := r.byType[t]
	if !ok {
		return nil, fmt.Errorf("lookup blueprint type %s: %w", t, errx.BlueprintNotFound(t.String()))
	}
	return def, nil
}

// cloneOptions copies an option slice together with the option slices nested
// inside Ref, InlineTrait, At, and Through, so registered traits never alias
// caller memory.
func cloneOptions(opts []Option) []Option {
	out := slices.Clone(opts)
	for i, o := range out {
		switch o := o.(type) {
		case refOption:
			out[i] = refOption{name: o.name, opts: cloneOptions(o.opts)}
		case inlineTraitOption:
			out[i] = inlineTraitOption{opts: cloneOptions(o.opts)}
		case atOption:
			out[i] = atOption{index: o.index, opts: cloneOptions(o.opts)}
		case throughOption:
			out[i] = throughOption{opts: cloneOptions(o.opts)}
		}
	}
	return out
}
