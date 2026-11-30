package seedling_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/mhiro2/seedling"
	"github.com/mhiro2/seedling/seedlingtest"
)

// batchCalls records each InsertBatch call as "<blueprint>x<records>".
type batchCalls []string

func (c *batchCalls) add(name string, n int) {
	*c = append(*c, fmt.Sprintf("%sx%d", name, n))
}

// batchInsert returns an InsertBatch callback that assigns IDs from ids and
// records the call.
func batchInsert[T any](calls *batchCalls, name string, ids *seedlingtest.IDSequence, setID func(*T, int)) func(context.Context, seedling.DBTX, []T) ([]T, error) {
	return func(_ context.Context, _ seedling.DBTX, vs []T) ([]T, error) {
		calls.add(name, len(vs))
		out := slices.Clone(vs)
		for i := range out {
			setID(&out[i], ids.Next())
		}
		return out, nil
	}
}

// registerBatchBasic registers company, user, project, and task blueprints
// that insert through InsertBatch only.
func registerBatchBasic(t *testing.T, calls *batchCalls) *seedling.Registry {
	t.Helper()
	reg := seedlingtest.NewRegistry()
	ids := seedlingtest.NewIDSequence()
	seedling.MustRegisterTo(reg, seedling.Blueprint[seedlingtest.Company]{
		Name: "company", Table: "companies", PKField: "ID",
		Defaults: func(*seedling.Scope) seedlingtest.Company { return seedlingtest.Company{Name: "acme"} },
		InsertBatch: batchInsert(calls, "company", ids, func(v *seedlingtest.Company, id int) {
			v.ID = id
		}),
	})
	seedling.MustRegisterTo(reg, seedling.Blueprint[seedlingtest.User]{
		Name: "user", Table: "users", PKField: "ID",
		Relations: []seedling.Relation{
			{Name: "company", Kind: seedling.BelongsTo, LocalField: "CompanyID", RefBlueprint: "company"},
		},
		InsertBatch: batchInsert(calls, "user", ids, func(v *seedlingtest.User, id int) { v.ID = id }),
	})
	seedling.MustRegisterTo(reg, seedling.Blueprint[seedlingtest.Project]{
		Name: "project", Table: "projects", PKField: "ID",
		Relations: []seedling.Relation{
			{Name: "company", Kind: seedling.BelongsTo, LocalField: "CompanyID", RefBlueprint: "company"},
		},
		InsertBatch: batchInsert(calls, "project", ids, func(v *seedlingtest.Project, id int) { v.ID = id }),
	})
	seedling.MustRegisterTo(reg, seedling.Blueprint[seedlingtest.Task]{
		Name: "task", Table: "tasks", PKField: "ID",
		Relations: []seedling.Relation{
			{Name: "project", Kind: seedling.BelongsTo, LocalField: "ProjectID", RefBlueprint: "project"},
			{Name: "assignee", Kind: seedling.BelongsTo, LocalField: "AssigneeUserID", RefBlueprint: "user"},
		},
		InsertBatch: batchInsert(calls, "task", ids, func(v *seedlingtest.Task, id int) { v.ID = id }),
	})
	return reg
}

func TestInsertBatch_InsertsOneCallPerBlueprintAndWave(t *testing.T) {
	// Arrange
	var calls batchCalls
	reg := registerBatchBasic(t, &calls)

	// Act
	result := seedling.NewSession[seedlingtest.Task](reg).InsertMany(t, nil, 3,
		seedling.Seq("Title", func(i int) string { return fmt.Sprintf("task-%d", i) }),
	)

	// Assert
	// InsertMany shares the belongs-to parents of the batch, so the companies
	// form the first wave, the project and user the second, and the tasks the
	// last.
	if want := []string{"companyx2", "projectx1", "userx1", "taskx3"}; !slices.Equal(calls, want) {
		t.Fatalf("got InsertBatch calls %v, want %v", calls, want)
	}
	user := seedling.MustNodeAs[seedlingtest.User](result, "user")
	project := seedling.MustNodeAs[seedlingtest.Project](result, "project")
	for i, task := range result.Roots() {
		if task.ID == 0 || task.Title != fmt.Sprintf("task-%d", i) {
			t.Fatalf("root %d = %+v, want an inserted task-%d", i, task, i)
		}
		if task.ProjectID != project.ID || task.AssigneeUserID != user.ID {
			t.Fatalf("root %d = %+v, want FKs to project %d and user %d", i, task, project.ID, user.ID)
		}
	}
}

func TestInsertBatch_PrefersInsertForSingleRecord(t *testing.T) {
	// Arrange
	var calls batchCalls
	inserts := 0
	reg := seedlingtest.NewRegistry()
	seedling.MustRegisterTo(reg, seedling.Blueprint[seedlingtest.Company]{
		Name: "company", Table: "companies", PKField: "ID",
		Insert: func(_ context.Context, _ seedling.DBTX, v seedlingtest.Company) (seedlingtest.Company, error) {
			inserts++
			v.ID = 100
			return v, nil
		},
		InsertBatch: batchInsert(&calls, "company", seedlingtest.NewIDSequence(), func(v *seedlingtest.Company, id int) {
			v.ID = id
		}),
	})

	// Act
	one := seedling.NewSession[seedlingtest.Company](reg).InsertOne(t, nil).Root()
	many := seedling.NewSession[seedlingtest.Company](reg).InsertMany(t, nil, 2).Roots()

	// Assert
	if inserts != 1 || one.ID != 100 {
		t.Fatalf("got %d Insert calls and root %+v, want InsertOne to use Insert", inserts, one)
	}
	if want := []string{"companyx2"}; !slices.Equal(calls, want) {
		t.Fatalf("got InsertBatch calls %v, want %v", calls, want)
	}
	if many[0].ID != 1 || many[1].ID != 2 {
		t.Fatalf("got roots %+v, want IDs in batch order", many)
	}
}

func TestInsertBatch_SkipsProvidedRecords(t *testing.T) {
	// Arrange
	var calls batchCalls
	reg := registerBatchBasic(t, &calls)
	existing := seedlingtest.Company{ID: 99, Name: "existing"}

	// Act
	result := seedling.NewSession[seedlingtest.User](reg).InsertMany(t, nil, 2,
		seedling.Use("company", existing),
	)

	// Assert
	if want := []string{"userx2"}; !slices.Equal(calls, want) {
		t.Fatalf("got InsertBatch calls %v, want %v", calls, want)
	}
	for _, user := range result.Roots() {
		if user.CompanyID != existing.ID {
			t.Fatalf("got user %+v, want company %d", user, existing.ID)
		}
	}
}

func TestInsertBatch_FailedCallCompletesNoneOfItsRecords(t *testing.T) {
	// Arrange
	var calls batchCalls
	reg := registerBatchBasic(t, &calls)
	batchErr := errors.New("duplicate key")
	ids := seedlingtest.NewIDSequence()
	seedling.MustRegisterTo(reg, seedling.Blueprint[seedlingtest.Department]{
		Name: "department", Table: "departments", PKField: "ID",
		InsertBatch: batchInsert(&calls, "department", ids, func(v *seedlingtest.Department, id int) { v.ID = id }),
	})
	seedling.MustRegisterTo(reg, seedling.Blueprint[seedlingtest.Employee]{
		Name: "employee", Table: "employees", PKField: "ID",
		Relations: []seedling.Relation{
			{Name: "department", Kind: seedling.BelongsTo, LocalField: "DepartmentID", RefBlueprint: "department"},
		},
		InsertBatch: func(context.Context, seedling.DBTX, []seedlingtest.Employee) ([]seedlingtest.Employee, error) {
			return nil, batchErr
		},
	})

	// Act
	result, err := seedling.NewSession[seedlingtest.Employee](reg).InsertManyE(t.Context(), nil, 2)

	// Assert
	if !errors.Is(err, batchErr) || !errors.Is(err, seedling.ErrInsertFailed) {
		t.Fatalf("got %v, want the InsertBatch error wrapped in ErrInsertFailed", err)
	}
	var ife *seedling.InsertFailedError
	if !errors.As(err, &ife) {
		t.Fatalf("got %T, want *InsertFailedError", err)
	}
	if got, want := ife.Paths(), []string{"employee[0]", "employee[1]"}; !slices.Equal(got, want) {
		t.Fatalf("got failed paths %v, want %v", got, want)
	}
	if result.Len() != 0 {
		t.Fatalf("got %d completed roots, want none", result.Len())
	}
	if _, ok := result.Node("department"); !ok {
		t.Fatal("want the department of the earlier wave in the partial result")
	}
}

func TestInsertBatch_RejectsWrongResultCount(t *testing.T) {
	// Arrange
	reg := seedlingtest.NewRegistry()
	seedling.MustRegisterTo(reg, seedling.Blueprint[seedlingtest.Company]{
		Name: "company", Table: "companies", PKField: "ID",
		InsertBatch: func(_ context.Context, _ seedling.DBTX, vs []seedlingtest.Company) ([]seedlingtest.Company, error) {
			return vs[:1], nil
		},
	})

	// Act
	result, err := seedling.NewSession[seedlingtest.Company](reg).InsertManyE(t.Context(), nil, 2)

	// Assert
	if !errors.Is(err, seedling.ErrInsertFailed) || !errors.Is(err, seedling.ErrInvalidOption) {
		t.Fatalf("got %v, want ErrInsertFailed and ErrInvalidOption", err)
	}
	if len(result.All()) != 0 {
		t.Fatalf("got %d completed nodes, want none", len(result.All()))
	}
}

func TestInsertBatch_RejectsNilValue(t *testing.T) {
	// Arrange
	reg := seedlingtest.NewRegistry()
	seedling.MustRegisterTo(reg, seedling.Blueprint[*seedlingtest.Company]{
		Name: "company", Table: "companies", PKField: "ID",
		InsertBatch: func(_ context.Context, _ seedling.DBTX, vs []*seedlingtest.Company) ([]*seedlingtest.Company, error) {
			return make([]*seedlingtest.Company, len(vs)), nil
		},
	})

	// Act
	_, err := seedling.NewSession[*seedlingtest.Company](reg).InsertManyE(t.Context(), nil, 2)

	// Assert
	if !errors.Is(err, seedling.ErrInsertFailed) {
		t.Fatalf("got %v, want ErrInsertFailed", err)
	}
}

func TestRegister_RequiresInsertOrInsertBatch(t *testing.T) {
	// Arrange
	reg := seedlingtest.NewRegistry()

	// Act
	err := seedling.RegisterTo(reg, seedling.Blueprint[seedlingtest.Company]{Name: "company"})

	// Assert
	if !errors.Is(err, seedling.ErrInvalidOption) {
		t.Fatalf("got %v, want ErrInvalidOption", err)
	}
}
