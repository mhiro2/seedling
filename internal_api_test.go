package seedling

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/mhiro2/seedling/internal/errx"
	"github.com/mhiro2/seedling/internal/executor"
	"github.com/mhiro2/seedling/internal/graph"
)

type internalCompany struct {
	ID   int
	Name string
}

func TestRegistryAdapter_LookupByName(t *testing.T) {
	// Arrange
	reg := NewRegistry()
	err := RegisterTo(reg, Blueprint[internalCompany]{
		Name:    "company",
		Table:   "companies",
		PKField: "ID",
		Defaults: func(*Scope) internalCompany {
			return internalCompany{Name: "test-company"}
		},
		Insert: func(_ context.Context, _ DBTX, v internalCompany) (internalCompany, error) {
			v.ID = 1
			return v, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	adapter := newRegistryAdapter(reg, nil)

	// Act
	def, err := adapter.LookupByName("company")
	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if def.Name != "company" {
		t.Fatalf("got %v, want %v", def.Name, "company")
	}
	if !reflect.DeepEqual(def.PKFields, []string{"ID"}) {
		t.Fatalf("got %v, want %v", def.PKFields, []string{"ID"})
	}
	if def.ModelType != reflect.TypeFor[internalCompany]() {
		t.Fatalf("got %v, want %v", def.ModelType, reflect.TypeFor[internalCompany]())
	}
}

func TestRegistryAdapter_LookupByName_Missing(t *testing.T) {
	// Arrange
	adapter := newRegistryAdapter(NewRegistry(), nil)

	// Act
	def, err := adapter.LookupByName("missing")

	// Assert
	if def != nil {
		t.Fatalf("expected nil, got %v", def)
	}
	if !errors.Is(err, errx.ErrBlueprintNotFound) {
		t.Fatalf("got %v, want %v", err, errx.ErrBlueprintNotFound)
	}
}

func TestResult_Nodes_ReturnsSortedMatches(t *testing.T) {
	// Arrange
	result := Result[internalCompany]{
		nodes: map[string]executor.NodeResult{
			"root.b": {Name: "company", Value: internalCompany{ID: 2, Name: "second"}},
			"root.a": {Name: "company", Value: internalCompany{ID: 1, Name: "first"}},
			"root.u": {Name: "user", Value: "ignored"},
		},
	}

	// Act
	nodes := result.Nodes("company")

	// Assert
	if len(nodes) != 2 {
		t.Fatalf("got len %d, want %d", len(nodes), 2)
	}
	if nodes[0].Name() != "company" {
		t.Fatalf("got %v, want %v", nodes[0].Name(), "company")
	}
	if !reflect.DeepEqual(nodes[0].Value(), internalCompany{ID: 1, Name: "first"}) {
		t.Fatalf("got %v, want %v", nodes[0].Value(), internalCompany{ID: 1, Name: "first"})
	}
	if !reflect.DeepEqual(nodes[1].Value(), internalCompany{ID: 2, Name: "second"}) {
		t.Fatalf("got %v, want %v", nodes[1].Value(), internalCompany{ID: 2, Name: "second"})
	}
}

func TestNodeAs_ReturnsTypedMatch(t *testing.T) {
	// Arrange
	result := Result[internalCompany]{
		nodes: map[string]executor.NodeResult{
			"root": {Name: "company", Value: internalCompany{ID: 7, Name: "root"}},
		},
	}

	// Act
	node, ok, err := NodeAs[internalCompany](result, "company")
	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("expected true")
	}
	if !reflect.DeepEqual(node, internalCompany{ID: 7, Name: "root"}) {
		t.Fatalf("got %v, want %v", node, internalCompany{ID: 7, Name: "root"})
	}
}

func TestNodeAs_ReturnsTypeMismatch(t *testing.T) {
	// Arrange
	result := Result[internalCompany]{
		nodes: map[string]executor.NodeResult{
			"root": {Name: "company", Value: internalCompany{ID: 7, Name: "root"}},
		},
	}

	// Act
	_, ok, err := NodeAs[string](result, "company")

	// Assert
	if !ok {
		t.Fatal("expected true")
	}
	if !errors.Is(err, ErrTypeMismatch) {
		t.Fatalf("got %v, want %v", err, ErrTypeMismatch)
	}
}

func TestNodesAs_ReturnsTypedMatches(t *testing.T) {
	// Arrange
	result := Result[internalCompany]{
		nodes: map[string]executor.NodeResult{
			"root.b": {Name: "company", Value: internalCompany{ID: 2, Name: "second"}},
			"root.a": {Name: "company", Value: internalCompany{ID: 1, Name: "first"}},
		},
	}

	// Act
	nodes, err := NodesAs[internalCompany](result, "company")
	// Assert
	if err != nil {
		t.Fatal(err)
	}
	want := []internalCompany{
		{ID: 1, Name: "first"},
		{ID: 2, Name: "second"},
	}
	if !reflect.DeepEqual(nodes, want) {
		t.Fatalf("mismatch:\ngot:  %+v\nwant: %+v", nodes, want)
	}
}

func TestResult_Nodes_ReturnsNilWhenMissing(t *testing.T) {
	// Arrange
	result := Result[internalCompany]{nodes: map[string]executor.NodeResult{}}

	// Act
	nodes := result.Nodes("company")

	// Assert
	if nodes != nil {
		t.Fatalf("expected nil, got %v", nodes)
	}
}

func TestResult_MustNode_ReturnsMatch(t *testing.T) {
	// Arrange
	result := Result[internalCompany]{
		nodes: map[string]executor.NodeResult{
			"root": {Name: "company", Value: internalCompany{ID: 7, Name: "root"}},
		},
	}

	// Act
	node := result.MustNode("company")

	// Assert
	if node.Name() != "company" {
		t.Fatalf("got %v, want %v", node.Name(), "company")
	}
	if !reflect.DeepEqual(node.Value(), internalCompany{ID: 7, Name: "root"}) {
		t.Fatalf("got %v, want %v", node.Value(), internalCompany{ID: 7, Name: "root"})
	}
}

func TestResult_DebugString_Empty(t *testing.T) {
	// Arrange
	result := Result[internalCompany]{}

	// Act
	out := result.DebugString()

	// Assert
	if out != "(empty)" {
		t.Fatalf("got %v, want %v", out, "(empty)")
	}
}

func TestBatchResult_RootAccessors(t *testing.T) {
	// Arrange
	result := BatchResult[internalCompany]{
		roots: []internalCompany{
			{ID: 1, Name: "one"},
			{ID: 2, Name: "two"},
		},
		rootIndices: []int{0, 1},
		rootIDs:     []string{"root[0]", "root[1]"},
	}

	// Act
	roots := result.Roots()
	root, ok := result.RootAt(1)

	// Assert
	if len(roots) != 2 {
		t.Fatalf("got %v, want %v", len(roots), 2)
	}
	if !ok {
		t.Fatal("expected root at index 1")
	}
	if got, want := root.Name, "two"; got != want {
		t.Fatalf("got %v, want %v", got, want)
	}
	roots[0].Name = "changed"
	if got, want := result.MustRootAt(0).Name, "one"; got != want {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestBatchResult_NodeAt_ReturnsSharedAncestorWithoutCrossingRoots(t *testing.T) {
	// Arrange
	g := graph.New()
	shared := &graph.Node{ID: "shared.project", BlueprintName: "project"}
	root0 := &graph.Node{ID: "root[0]", BlueprintName: "task"}
	root1 := &graph.Node{ID: "root[1]", BlueprintName: "task"}
	assignee0 := &graph.Node{ID: "root[0].assignee", BlueprintName: "user"}
	g.AddNode(shared)
	g.AddNode(root0)
	g.AddNode(root1)
	g.AddNode(assignee0)
	g.AddEdge(shared, root0, "ProjectID")
	g.AddEdge(shared, root1, "ProjectID")
	g.AddEdge(root0, assignee0, "TaskID")

	result := BatchResult[internalCompany]{
		roots:       []internalCompany{{ID: 1, Name: "one"}, {ID: 2, Name: "two"}},
		rootIndices: []int{0, 1},
		rootIDs:     []string{"root[0]", "root[1]"},
		nodes: map[string]executor.NodeResult{
			"shared.project":   {Name: "project", Value: "shared-project"},
			"root[0]":          {Name: "task", Value: "task-0"},
			"root[1]":          {Name: "task", Value: "task-1"},
			"root[0].assignee": {Name: "user", Value: "user-0"},
		},
		graph: g,
	}

	// Act
	project0, ok0 := result.NodeAt(0, "project")
	project1, ok1 := result.NodeAt(1, "project")
	_, assigneeForRoot1 := result.NodeAt(1, "user")

	// Assert
	if !ok0 || !ok1 {
		t.Fatal("expected project node for both roots")
	}
	if got, want := project0.Value(), "shared-project"; got != want {
		t.Fatalf("got %v, want %v", got, want)
	}
	if got, want := project1.Value(), "shared-project"; got != want {
		t.Fatalf("got %v, want %v", got, want)
	}
	if assigneeForRoot1 {
		t.Fatal("expected root 1 lookup to exclude root 0 descendant nodes")
	}
}

func TestSessionBuildE_ReturnsErrorForUnknownTrait(t *testing.T) {
	// Arrange
	reg := NewRegistry()
	err := RegisterTo(reg, Blueprint[internalCompany]{
		Name:    "company",
		Table:   "companies",
		PKField: "ID",
		Insert: func(_ context.Context, _ DBTX, v internalCompany) (internalCompany, error) {
			return v, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Act
	plan, err := NewSession[internalCompany](reg).BuildE(BlueprintTrait("missing"))

	// Assert
	if plan != nil {
		t.Fatalf("expected nil, got %v", plan)
	}
	if !errors.Is(err, ErrInvalidOption) {
		t.Fatalf("got %v, want %v", err, ErrInvalidOption)
	}
	if err == nil || !strings.Contains(err.Error(), `trait "missing" not defined`) {
		t.Fatalf("expected error containing %q, got %v", `trait "missing" not defined`, err)
	}
}

func TestRelationConstructors(t *testing.T) {
	tests := []struct {
		name string
		got  Relation
		want Relation
	}{
		{
			name: "belongs to",
			got:  BelongsToRelation("company", "company", false, "CompanyID"),
			want: Relation{
				Name:         "company",
				Kind:         BelongsTo,
				LocalField:   "CompanyID",
				LocalFields:  []string{"CompanyID"},
				RefBlueprint: "company",
			},
		},
		{
			name: "belongs to with composite key uses first field",
			got:  BelongsToRelation("tenant_user", "user", true, "TenantID", "UserID"),
			want: Relation{
				Name:         "tenant_user",
				Kind:         BelongsTo,
				LocalField:   "TenantID",
				LocalFields:  []string{"TenantID", "UserID"},
				RefBlueprint: "user",
				Optional:     true,
			},
		},
		{
			name: "belongs to without fields",
			got:  BelongsToRelation("company", "company", false),
			want: Relation{
				Name:         "company",
				Kind:         BelongsTo,
				RefBlueprint: "company",
			},
		},
		{
			name: "has many",
			got:  HasManyRelation("users", "user", false, 2, "CompanyID"),
			want: Relation{
				Name:         "users",
				Kind:         HasMany,
				LocalField:   "CompanyID",
				LocalFields:  []string{"CompanyID"},
				RefBlueprint: "user",
				Count:        2,
			},
		},
		{
			name: "many to many",
			got:  ManyToManyRelation("tags", "article_tag", "tag", false, 3, []string{"ArticleID"}, []string{"TagID"}),
			want: Relation{
				Name:             "tags",
				Kind:             ManyToMany,
				LocalField:       "ArticleID",
				LocalFields:      []string{"ArticleID"},
				RefBlueprint:     "tag",
				ThroughBlueprint: "article_tag",
				RemoteField:      "TagID",
				RemoteFields:     []string{"TagID"},
				Count:            3,
			},
		},
		{
			name: "many to many with composite keys uses first fields",
			got:  ManyToManyRelation("tags", "article_tag", "tag", false, 1, []string{"TenantID", "ArticleID"}, []string{"TenantID", "TagID"}),
			want: Relation{
				Name:             "tags",
				Kind:             ManyToMany,
				LocalField:       "TenantID",
				LocalFields:      []string{"TenantID", "ArticleID"},
				RefBlueprint:     "tag",
				ThroughBlueprint: "article_tag",
				RemoteField:      "TenantID",
				RemoteFields:     []string{"TenantID", "TagID"},
				Count:            1,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Assert
			if !reflect.DeepEqual(tt.got, tt.want) {
				t.Fatalf("mismatch:\ngot:  %+v\nwant: %+v", tt.got, tt.want)
			}
		})
	}
}

func TestNormalizeRelations_DefaultsToRequiredUnlessOptional(t *testing.T) {
	// Arrange
	rels := []Relation{
		{Name: "default", Kind: BelongsTo, RefBlueprint: "company"},
		{Name: "optional", Kind: BelongsTo, RefBlueprint: "company", Optional: true},
	}

	// Act
	got := normalizeRelations(rels)

	// Assert
	if !got[0].required {
		t.Fatal("expected true")
	}
	if got[1].required {
		t.Fatal("expected false")
	}
}

func TestPlanValidate_DetectsCycles(t *testing.T) {
	// Arrange
	g := graph.New()
	a := &graph.Node{ID: "a", BlueprintName: "a"}
	b := &graph.Node{ID: "b", BlueprintName: "b"}
	g.AddNode(a)
	g.AddNode(b)
	g.AddEdge(a, b, "AID")
	g.AddEdge(b, a, "BID")

	plan := &Plan[internalCompany]{graph: g}

	// Act
	err := plan.Validate()

	// Assert
	if !errors.Is(err, errx.ErrCycleDetected) {
		t.Fatalf("got %v, want %v", err, errx.ErrCycleDetected)
	}
}

func TestNodesAs_ReturnsTypeMismatch(t *testing.T) {
	// Arrange
	result := Result[internalCompany]{
		nodes: map[string]executor.NodeResult{
			"root.a": {Name: "company", Value: internalCompany{ID: 1, Name: "first"}},
		},
	}

	// Act
	_, err := NodesAs[string](result, "company")

	// Assert
	if !errors.Is(err, ErrTypeMismatch) {
		t.Fatalf("got %v, want %v", err, ErrTypeMismatch)
	}
}

func TestMustNodeAs_PanicsOnTypeMismatch(t *testing.T) {
	// Arrange
	result := Result[internalCompany]{
		nodes: map[string]executor.NodeResult{
			"root": {Name: "company", Value: internalCompany{ID: 7}},
		},
	}

	// Act & Assert
	defer func() {
		r := recover()
		if r == nil {
			t.Fatal("expected panic")
		}
	}()
	MustNodeAs[string](result, "company")
}

func TestRegistryAdapter_LookupByType(t *testing.T) {
	// Arrange
	reg := NewRegistry()
	err := RegisterTo(reg, Blueprint[internalCompany]{
		Name:    "company",
		Table:   "companies",
		PKField: "ID",
		Insert: func(_ context.Context, _ DBTX, v internalCompany) (internalCompany, error) {
			return v, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	adapter := newRegistryAdapter(reg, nil)

	// Act
	def, err := adapter.LookupByType(reflect.TypeFor[internalCompany]())
	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if def.Name != "company" {
		t.Fatalf("got %v, want %v", def.Name, "company")
	}

	// Act: second call should use cache
	def2, err := adapter.LookupByType(reflect.TypeFor[internalCompany]())
	if err != nil {
		t.Fatal(err)
	}
	if def2 != def {
		t.Fatal("expected cached result")
	}
}

func TestToOptionSet_Nil(t *testing.T) {
	// Arrange

	// Act
	got := toOptionSet(nil)

	// Assert
	if got != nil {
		t.Fatalf("expected nil, got %v", got)
	}
}

type internalWidget struct {
	ID int
}

func TestPlanInsertE_RootTypeMismatch(t *testing.T) {
	// The execution root is normally guaranteed to be T by register-time type
	// validation. Executing a graph built for one type as a Plan of another
	// type must return a typed ErrTypeMismatch instead of panicking on the
	// unchecked root assertion, mirroring InsertManyE.
	reg := NewRegistry()
	insertCalls := 0
	err := RegisterTo(reg, Blueprint[internalCompany]{
		Name:    "company",
		Table:   "companies",
		PKField: "ID",
		Defaults: func(*Scope) internalCompany {
			return internalCompany{Name: "test-company"}
		},
		Insert: func(_ context.Context, _ DBTX, v internalCompany) (internalCompany, error) {
			insertCalls++
			v.ID = 1
			return v, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	plan, err := NewSession[internalCompany](reg).BuildE()
	if err != nil {
		t.Fatal(err)
	}

	// Reinterpret the company graph as a plan for an unrelated type.
	mismatched := &Plan[internalWidget]{
		graph:    plan.graph,
		registry: plan.registry,
	}

	_, err = mismatched.InsertE(context.Background(), nil)
	if err == nil {
		t.Fatal("expected error for root type mismatch")
	}
	if !errors.Is(err, ErrTypeMismatch) {
		t.Fatalf("got %v, want %v", err, ErrTypeMismatch)
	}
	if insertCalls != 0 {
		t.Fatalf("got %d Insert calls before root type validation, want 0", insertCalls)
	}
}

func TestPlan_DebugString_NilGraph(t *testing.T) {
	// A zero-value Plan has no graph; DebugString/DryRunString must report it
	// as empty instead of panicking, symmetric with Result.DebugString.
	var p Plan[internalCompany]

	if got := p.DebugString(); got != "(empty)" {
		t.Fatalf("DebugString got %q, want %q", got, "(empty)")
	}
	if got := p.DryRunString(); got != "(empty)" {
		t.Fatalf("DryRunString got %q, want %q", got, "(empty)")
	}
}

func TestScopeSeed_TellsApartPackagesAndTests(t *testing.T) {
	// Act
	pkg := binaryPath()
	seeds := map[uint64]string{}
	for _, binary := range []string{pkg, "example.com/other.test"} {
		for _, name := range []string{"TestCreate", "TestUpdate"} {
			seeds[scopeSeed(binary, name)] = binary + " " + name
		}
	}

	// Assert
	if pkg != "github.com/mhiro2/seedling.test" {
		t.Fatalf("binaryPath() = %q, want the package under test", pkg)
	}
	if len(seeds) != 4 {
		t.Fatalf("got seeds for %v, want a different one for each package and test", seeds)
	}
	if got, want := TestScope(t).seed, scopeSeed(pkg, t.Name()); got != want {
		t.Fatalf("TestScope seed = %d, want %d", got, want)
	}
}
