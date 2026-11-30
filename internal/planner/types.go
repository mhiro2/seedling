package planner

import (
	"context"
	"math/rand/v2"
	"reflect"

	"github.com/mhiro2/seedling/internal/field"
	"github.com/mhiro2/seedling/internal/graph"
)

// RelationKind is the planner's canonical relation kind.
type RelationKind string

const (
	BelongsTo  RelationKind = "belongs_to"
	HasMany    RelationKind = "has_many"
	ManyToMany RelationKind = "many_to_many"
)

// BlueprintDef is the planner's view of a registered blueprint.
type BlueprintDef struct {
	Name      string
	Table     string
	PKFields  []string
	Relations []RelationDef
	Defaults  func() any
	NewRand   func() *rand.Rand // source for Generate options without WithRand; nil uses a fixed seed
	Insert    func(ctx context.Context, db, v any) (any, error)
	// InsertBatch inserts several records of the blueprint in one call and
	// returns them in the order given. Nil when the blueprint inserts one
	// record at a time.
	InsertBatch func(ctx context.Context, db any, vs []any) ([]any, error)
	Delete      func(ctx context.Context, db, v any) error
	ModelType   reflect.Type
}

// RelationDef is the planner's view of a relation.
type RelationDef struct {
	Name             string
	Kind             RelationKind
	LocalFields      []string
	RefFields        []string
	RefBlueprint     string
	ThroughBlueprint string
	RemoteFields     []string
	Required         bool
	Count            int                         // For has_many/many_to_many: number of records to create; zero (including unset) creates none
	When             func(any) (bool, error)     // Optional predicate: expand only when true
	Convert          map[string]*field.Converter // child FK field name → converter for its referenced parent value
}

// Registry is the interface the planner uses to look up blueprints.
type Registry interface {
	LookupByName(name string) (*BlueprintDef, error)
	LookupByType(t reflect.Type) (*BlueprintDef, error)
}

type WithFn func(value any) (any, error)

type GenerateFn func(r *rand.Rand, value any) (any, error)

// FieldSet is one Set option. Sets apply in order, so a later Set wins even
// when it targets a promoted field of a struct an earlier Set replaced.
type FieldSet struct {
	Field string
	Value any
}

// OptionSet holds parsed options for a single node.
type OptionSet struct {
	Sets        []FieldSet                         // Set options in the order they were written
	Uses        map[string]any                     // belongs-to relation name → existing value
	Refs        map[string]*OptionSet              // belongs-to relation name → nested options
	Collections map[string][]ElementOptions        // has-many/many-to-many relation name → per-element options
	Links       map[string]int                     // belongs-to relation name → index of an earlier root in PlanRoots
	Omits       map[string]bool                    // relation name → true
	Whens       map[string]func(any) (bool, error) // relation name → dynamic expansion predicate
	WithFns     []WithFn                           // typed root mutators
	GenFns      []GenerateFn                       // typed rand-driven mutators
	Rand        *rand.Rand                         // RNG used by GenFns
	Only        map[string]bool                    // nil = expand all; non-nil = lazy mode (root-level relation filter)
	MaxNodes    int                                // root only: positive = most nodes the plan may hold
}

// ElementOptions configures one element of a has-many or many-to-many
// relation. A configured relation creates exactly one record per element,
// replacing the relation's Count.
type ElementOptions struct {
	Opts    *OptionSet // options for the related record
	Through *OptionSet // options for the join record (many-to-many only)
	Use     any        // existing related record (many-to-many only); nil creates one
}

// PlanResult is the output of the planner.
type PlanResult struct {
	Graph *graph.Graph
}

// Root is one root record planned by PlanRoots.
type Root struct {
	Type reflect.Type
	Opts *OptionSet
}

// PlanManyResult is the output of the batch planner.
type PlanManyResult struct {
	Graph   *graph.Graph
	RootIDs []string
}
