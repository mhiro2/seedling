package seedling_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/mhiro2/seedling"
	"github.com/mhiro2/seedling/seedlingtest"
)

type (
	Company        = seedlingtest.Company
	User           = seedlingtest.User
	Project        = seedlingtest.Project
	Task           = seedlingtest.Task
	Department     = seedlingtest.Department
	Employee       = seedlingtest.Employee
	Region         = seedlingtest.Region
	Deployment     = seedlingtest.Deployment
	Article        = seedlingtest.Article
	Tag            = seedlingtest.Tag
	ArticleTag     = seedlingtest.ArticleTag
	PtrModel       = seedlingtest.PtrModel
	InterfaceModel = seedlingtest.InterfaceModel
)

var (
	testRegistries sync.Map // map[testing.TB]*seedling.Registry
	sharedIDs      = seedlingtest.NewIDSequence()
)

func nextID() int {
	return sharedIDs.Next()
}

func useTestRegistry(tb testing.TB, reg *seedling.Registry) {
	tb.Helper()
	testRegistries.Store(tb, reg)
	tb.Cleanup(func() {
		testRegistries.Delete(tb)
	})
}

func getTestRegistry(tb testing.TB) *seedling.Registry {
	tb.Helper()
	v, ok := testRegistries.Load(tb)
	if !ok {
		tb.Fatal("test registry not set; call useTestRegistry first")
	}
	return v.(*seedling.Registry)
}

func session[T any](tb testing.TB) seedling.Session[T] {
	tb.Helper()
	return seedling.NewSession[T](getTestRegistry(tb))
}

func insertOne[T any](tb testing.TB, db seedling.DBTX, opts ...seedling.Option) T {
	tb.Helper()
	return session[T](tb).InsertOne(tb, db, opts...).Root()
}

func insertMany[T any](tb testing.TB, db seedling.DBTX, n int, opts ...seedling.Option) []T {
	tb.Helper()
	return session[T](tb).InsertMany(tb, db, n, opts...).Roots()
}

func insertManyE[T any](ctx context.Context, tb testing.TB, db seedling.DBTX, n int, opts ...seedling.Option) (seedling.BatchResult[T], error) {
	tb.Helper()
	result, err := session[T](tb).InsertManyE(ctx, db, n, opts...)
	if err != nil {
		var zero seedling.BatchResult[T]
		return zero, fmt.Errorf("insert many test helper: %w", err)
	}
	return result, nil
}

func build[T any](tb testing.TB, opts ...seedling.Option) *seedling.Plan[T] {
	tb.Helper()
	return session[T](tb).Build(tb, opts...)
}

func buildE[T any](tb testing.TB, opts ...seedling.Option) (*seedling.Plan[T], error) {
	tb.Helper()
	plan, err := session[T](tb).BuildE(opts...)
	if err != nil {
		return nil, fmt.Errorf("build test helper: %w", err)
	}
	return plan, nil
}

func setupBlueprints(tb testing.TB) {
	tb.Helper()
	reg := seedlingtest.NewRegistry()
	seedlingtest.RegisterBasic(tb, reg, seedlingtest.DefaultBasicInserters(seedlingtest.NewIDSequence()))
	useTestRegistry(tb, reg)
}

func setupHasManyBlueprints(tb testing.TB) {
	tb.Helper()
	reg := seedlingtest.NewRegistry()
	seedlingtest.RegisterHasMany(tb, reg, seedlingtest.DefaultHasManyInserters(seedlingtest.NewIDSequence()))
	useTestRegistry(tb, reg)
}

func setupCompositePKBlueprints(tb testing.TB) {
	tb.Helper()
	reg := seedlingtest.NewRegistry()
	seedlingtest.RegisterCompositePK(tb, reg, seedlingtest.DefaultCompositePKInserters(seedlingtest.NewIDSequence()))
	useTestRegistry(tb, reg)
}

func setupManyToManyBlueprints(tb testing.TB) {
	tb.Helper()
	reg := seedlingtest.NewRegistry()
	seedlingtest.RegisterManyToMany(tb, reg, seedlingtest.DefaultManyToManyInserters(seedlingtest.NewIDSequence()))
	useTestRegistry(tb, reg)
}

func setupOptionalBelongsToBlueprints(tb testing.TB) {
	tb.Helper()
	reg := seedlingtest.NewRegistry()
	ids := seedlingtest.NewIDSequence()

	seedling.MustRegisterTo(reg, seedling.Blueprint[Company]{
		Name:    "company",
		Table:   "companies",
		PKField: "ID",
		Defaults: func(*seedling.Scope) Company {
			return Company{Name: "test-company"}
		},
		Insert: func(_ context.Context, _ seedling.DBTX, v Company) (Company, error) {
			v.ID = ids.Next()
			return v, nil
		},
	})

	seedling.MustRegisterTo(reg, seedling.Blueprint[User]{
		Name:    "user",
		Table:   "users",
		PKField: "ID",
		Defaults: func(*seedling.Scope) User {
			return User{Name: "test-user"}
		},
		Relations: []seedling.Relation{
			{Name: "company", Kind: seedling.BelongsTo, LocalField: "CompanyID", RefBlueprint: "company", Optional: true},
		},
		Insert: func(_ context.Context, _ seedling.DBTX, v User) (User, error) {
			v.ID = ids.Next()
			return v, nil
		},
	})

	useTestRegistry(tb, reg)
}

func setupOptionalHasManyBlueprints(tb testing.TB) {
	tb.Helper()
	reg := seedlingtest.NewRegistry()
	ids := seedlingtest.NewIDSequence()

	seedling.MustRegisterTo(reg, seedling.Blueprint[Department]{
		Name:    "department",
		Table:   "departments",
		PKField: "ID",
		Defaults: func(*seedling.Scope) Department {
			return Department{Name: "engineering"}
		},
		Relations: []seedling.Relation{
			{Name: "employees", Kind: seedling.HasMany, LocalField: "DepartmentID", RefBlueprint: "employee", Count: 2, Optional: true},
		},
		Insert: func(_ context.Context, _ seedling.DBTX, v Department) (Department, error) {
			v.ID = ids.Next()
			return v, nil
		},
	})

	seedling.MustRegisterTo(reg, seedling.Blueprint[Employee]{
		Name:    "employee",
		Table:   "employees",
		PKField: "ID",
		Defaults: func(*seedling.Scope) Employee {
			return Employee{Name: "employee"}
		},
		Relations: []seedling.Relation{
			{Name: "department", Kind: seedling.BelongsTo, LocalField: "DepartmentID", RefBlueprint: "department"},
		},
		Insert: func(_ context.Context, _ seedling.DBTX, v Employee) (Employee, error) {
			v.ID = ids.Next()
			return v, nil
		},
	})

	useTestRegistry(tb, reg)
}

func setupOptionalManyToManyBlueprints(tb testing.TB) {
	tb.Helper()
	reg := seedlingtest.NewRegistry()
	ids := seedlingtest.NewIDSequence()

	seedling.MustRegisterTo(reg, seedling.Blueprint[Article]{
		Name:    "article",
		Table:   "articles",
		PKField: "ID",
		Defaults: func(*seedling.Scope) Article {
			return Article{Title: "seedling"}
		},
		Relations: []seedling.Relation{
			{
				Name:             "tags",
				Kind:             seedling.ManyToMany,
				LocalField:       "ArticleID",
				RemoteField:      "TagID",
				RefBlueprint:     "tag",
				ThroughBlueprint: "article_tag",
				Count:            2,
				Optional:         true,
			},
		},
		Insert: func(_ context.Context, _ seedling.DBTX, v Article) (Article, error) {
			v.ID = ids.Next()
			return v, nil
		},
	})

	seedling.MustRegisterTo(reg, seedling.Blueprint[Tag]{
		Name:    "tag",
		Table:   "tags",
		PKField: "ID",
		Defaults: func(*seedling.Scope) Tag {
			return Tag{Name: "tag"}
		},
		Insert: func(_ context.Context, _ seedling.DBTX, v Tag) (Tag, error) {
			v.ID = ids.Next()
			return v, nil
		},
	})

	seedling.MustRegisterTo(reg, seedling.Blueprint[ArticleTag]{
		Name:     "article_tag",
		Table:    "article_tags",
		PKFields: []string{"ArticleID", "TagID"},
		Defaults: func(*seedling.Scope) ArticleTag {
			return ArticleTag{}
		},
		Relations: []seedling.Relation{
			{Name: "article", Kind: seedling.BelongsTo, LocalField: "ArticleID", RefBlueprint: "article"},
			{Name: "tag", Kind: seedling.BelongsTo, LocalField: "TagID", RefBlueprint: "tag"},
		},
		Insert: func(_ context.Context, _ seedling.DBTX, v ArticleTag) (ArticleTag, error) {
			return v, nil
		},
	})

	useTestRegistry(tb, reg)
}

func TestInsertOne_Simple(t *testing.T) {
	// Arrange
	setupBlueprints(t)

	// Act
	company := insertOne[Company](t, nil)

	// Assert
	if company.ID == 0 {
		t.Fatal("expected non-zero ID")
	}
	if company.Name != "test-company" {
		t.Fatalf("got %v, want %v", company.Name, "test-company")
	}
}

func TestInsertOne_WithDependencies(t *testing.T) {
	// Arrange
	setupBlueprints(t)

	// Act
	task := insertOne[Task](t, nil)

	// Assert
	if task.ID == 0 {
		t.Fatal("expected non-zero ID")
	}
	if task.ProjectID == 0 {
		t.Fatal("expected non-zero ProjectID")
	}
	if task.AssigneeUserID == 0 {
		t.Fatal("expected non-zero AssigneeUserID")
	}
	if task.Title != "test-task" {
		t.Fatalf("got %v, want %v", task.Title, "test-task")
	}
}

func TestInsertOne_BelongsToDefaultsToRequired(t *testing.T) {
	// Arrange
	reg := seedlingtest.NewRegistry()
	ids := seedlingtest.NewIDSequence()

	seedling.MustRegisterTo(reg, seedling.Blueprint[Company]{
		Name:    "company",
		Table:   "companies",
		PKField: "ID",
		Defaults: func(*seedling.Scope) Company {
			return Company{Name: "test-company"}
		},
		Insert: func(_ context.Context, _ seedling.DBTX, v Company) (Company, error) {
			v.ID = ids.Next()
			return v, nil
		},
	})
	seedling.MustRegisterTo(reg, seedling.Blueprint[User]{
		Name:    "user",
		Table:   "users",
		PKField: "ID",
		Defaults: func(*seedling.Scope) User {
			return User{Name: "test-user"}
		},
		Relations: []seedling.Relation{
			{Name: "company", Kind: seedling.BelongsTo, LocalField: "CompanyID", RefBlueprint: "company"},
		},
		Insert: func(_ context.Context, _ seedling.DBTX, v User) (User, error) {
			v.ID = ids.Next()
			return v, nil
		},
	})
	useTestRegistry(t, reg)

	// Act
	user := insertOne[User](t, nil)

	// Assert
	if user.ID == 0 {
		t.Fatal("expected non-zero ID")
	}
	if user.CompanyID == 0 {
		t.Fatal("expected non-zero CompanyID")
	}
}

func TestInsertOne_Set(t *testing.T) {
	// Arrange
	setupBlueprints(t)

	// Act
	task := insertOne[Task](t, nil,
		seedling.Set("Title", "custom title"),
		seedling.Set("Status", "closed"),
	)

	// Assert
	if task.Title != "custom title" {
		t.Fatalf("got %v, want %v", task.Title, "custom title")
	}
	if task.Status != "closed" {
		t.Fatalf("got %v, want %v", task.Status, "closed")
	}
}

func TestInsertOne_Ref(t *testing.T) {
	// Arrange
	setupBlueprints(t)

	plan := build[Task](t,
		seedling.Ref("project",
			seedling.Set("Name", "custom-project"),
		),
	)

	// Act
	result := plan.Insert(t, nil)

	// Assert
	task := result.Root()
	if task.ProjectID == 0 {
		t.Fatal("expected non-zero ProjectID")
	}

	project, ok, err := seedling.NodeAs[Project](result, "project")
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("expected project node in result")
	}
	if project.Name != "custom-project" {
		t.Fatalf("got %v, want %v", project.Name, "custom-project")
	}
}

func TestRef_OptionalBelongsToExpandsRelation(t *testing.T) {
	// Arrange
	setupOptionalBelongsToBlueprints(t)
	plan := build[User](t,
		seedling.Ref("company", seedling.Set("Name", "custom-company")),
	)

	// Act
	result := plan.Insert(t, nil)

	// Assert
	user := result.Root()
	if user.CompanyID == 0 {
		t.Fatal("expected non-zero CompanyID")
	}
	company, ok, err := seedling.NodeAs[Company](result, "company")
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("expected company node in result")
	}
	if company.Name != "custom-company" {
		t.Fatalf("got %v, want %v", company.Name, "custom-company")
	}
}

func TestInsertMany(t *testing.T) {
	// Arrange
	setupBlueprints(t)

	// Act
	// The blueprint defaults Status to "open", so use a different value to
	// observe that Set reaches every record.
	tasks := insertMany[Task](t, nil, 3,
		seedling.Set("Status", "in_progress"),
	)

	// Assert
	if len(tasks) != 3 {
		t.Fatalf("got len %d, want %d", len(tasks), 3)
	}
	seen := make(map[int]bool, len(tasks))
	for i, task := range tasks {
		if task.ID == 0 {
			t.Fatalf("task[%d] ID should be set", i)
		}
		if seen[task.ID] {
			t.Fatalf("task[%d] ID %d is duplicated", i, task.ID)
		}
		seen[task.ID] = true
		if task.Status != "in_progress" {
			t.Fatalf("task[%d] Status should be in_progress, got %v", i, task.Status)
		}
	}
}

func TestInsertMany_BatchSharesBelongsToDependencies(t *testing.T) {
	// Arrange
	reg := seedlingtest.NewRegistry()
	ids := seedlingtest.NewIDSequence()
	inserters := seedlingtest.DefaultBasicInserters(ids)
	var companyCount int
	var userCount int
	var projectCount int
	var taskCount int

	inserters.Company = func(ctx context.Context, db seedling.DBTX, v Company) (Company, error) {
		companyCount++
		v.ID = ids.Next()
		return v, nil
	}
	inserters.User = func(ctx context.Context, db seedling.DBTX, v User) (User, error) {
		userCount++
		v.ID = ids.Next()
		return v, nil
	}
	inserters.Project = func(ctx context.Context, db seedling.DBTX, v Project) (Project, error) {
		projectCount++
		v.ID = ids.Next()
		return v, nil
	}
	inserters.Task = func(ctx context.Context, db seedling.DBTX, v Task) (Task, error) {
		taskCount++
		v.ID = ids.Next()
		return v, nil
	}

	seedlingtest.RegisterBasic(t, reg, inserters)
	useTestRegistry(t, reg)

	// Act
	tasks := insertMany[Task](t, nil, 3)

	// Assert
	if len(tasks) != 3 {
		t.Fatalf("got len %d, want %d", len(tasks), 3)
	}
	if companyCount != 2 {
		t.Fatalf("got %v, want %v", companyCount, 2)
	}
	if userCount != 1 {
		t.Fatalf("got %v, want %v", userCount, 1)
	}
	if projectCount != 1 {
		t.Fatalf("got %v, want %v", projectCount, 1)
	}
	if taskCount != 3 {
		t.Fatalf("got %v, want %v", taskCount, 3)
	}
	if tasks[0].ProjectID != tasks[1].ProjectID {
		t.Fatalf("got %v, want %v", tasks[0].ProjectID, tasks[1].ProjectID)
	}
	if tasks[1].ProjectID != tasks[2].ProjectID {
		t.Fatalf("got %v, want %v", tasks[1].ProjectID, tasks[2].ProjectID)
	}
	if tasks[0].AssigneeUserID != tasks[1].AssigneeUserID {
		t.Fatalf("got %v, want %v", tasks[0].AssigneeUserID, tasks[1].AssigneeUserID)
	}
	if tasks[1].AssigneeUserID != tasks[2].AssigneeUserID {
		t.Fatalf("got %v, want %v", tasks[1].AssigneeUserID, tasks[2].AssigneeUserID)
	}
}

func TestInsertMany_BatchSharesStaticRefDependencies(t *testing.T) {
	// Arrange
	reg := seedlingtest.NewRegistry()
	ids := seedlingtest.NewIDSequence()
	inserters := seedlingtest.DefaultBasicInserters(ids)
	var projectCount int
	var projectNames []string

	inserters.Project = func(ctx context.Context, db seedling.DBTX, v Project) (Project, error) {
		projectCount++
		projectNames = append(projectNames, v.Name)
		v.ID = ids.Next()
		return v, nil
	}

	seedlingtest.RegisterBasic(t, reg, inserters)
	useTestRegistry(t, reg)

	// Act
	tasks := insertMany[Task](t, nil, 2,
		seedling.Ref("project", seedling.Set("Name", "shared-project")),
	)

	// Assert
	if len(tasks) != 2 {
		t.Fatalf("got len %d, want %d", len(tasks), 2)
	}
	if projectCount != 1 {
		t.Fatalf("got %v, want %v", projectCount, 1)
	}
	if !reflect.DeepEqual(projectNames, []string{"shared-project"}) {
		t.Fatalf("got %v, want %v", projectNames, []string{"shared-project"})
	}
	if tasks[0].ProjectID != tasks[1].ProjectID {
		t.Fatalf("got %v, want %v", tasks[0].ProjectID, tasks[1].ProjectID)
	}
}

func TestInsertMany_BatchDoesNotShareSequenceSpecificDependencies(t *testing.T) {
	// Arrange
	reg := seedlingtest.NewRegistry()
	ids := seedlingtest.NewIDSequence()
	inserters := seedlingtest.DefaultBasicInserters(ids)
	var projectCount int

	inserters.Project = func(ctx context.Context, db seedling.DBTX, v Project) (Project, error) {
		projectCount++
		v.ID = ids.Next()
		return v, nil
	}

	seedlingtest.RegisterBasic(t, reg, inserters)
	useTestRegistry(t, reg)

	// Act
	tasks := insertMany[Task](t, nil, 2,
		seedling.SeqRef("project", func(i int) []seedling.Option {
			return []seedling.Option{seedling.Set("Name", fmt.Sprintf("project-%d", i))}
		}),
	)

	// Assert
	if len(tasks) != 2 {
		t.Fatalf("got len %d, want %d", len(tasks), 2)
	}
	if projectCount != 2 {
		t.Fatalf("got %v, want %v", projectCount, 2)
	}
	if tasks[0].ProjectID == tasks[1].ProjectID {
		t.Fatalf("expected different ProjectIDs, got %v and %v", tasks[0].ProjectID, tasks[1].ProjectID)
	}
}

func TestBuild_DebugString(t *testing.T) {
	tests := []struct {
		name  string
		build func(t *testing.T) string
		want  string
	}{
		{
			name: "dependency tree",
			build: func(t *testing.T) string {
				t.Helper()
				setupBlueprints(t)
				return build[Task](t).DebugString()
			},
			want: "task\n" +
				"├─ user\n" +
				"│  └─ company\n" +
				"└─ project\n" +
				"   └─ company\n",
		},
		{
			name: "set fields on root and ref",
			build: func(t *testing.T) string {
				t.Helper()
				setupBlueprints(t)
				return build[Task](t,
					seedling.Set("Title", "custom"),
					seedling.Ref("project", seedling.Set("Name", "proj")),
				).DebugString()
			},
			want: "task (Set: Title)\n" +
				"├─ user\n" +
				"│  └─ company\n" +
				"└─ project (Set: Name)\n" +
				"   └─ company\n",
		},
		{
			name: "has-many children",
			build: func(t *testing.T) string {
				t.Helper()
				setupHasManyBlueprints(t)
				return build[Department](t).DebugString()
			},
			want: "department\n" +
				"├─ employee\n" +
				"└─ employee\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Act
			got := tt.build(t)

			// Assert
			if got != tt.want {
				t.Fatalf("got debug output:\n%s\nwant:\n%s", got, tt.want)
			}
		})
	}
}

func TestPlan_InsertE_ReusesOriginalNodeValues(t *testing.T) {
	// Arrange
	reg := seedlingtest.NewRegistry()
	ids := seedlingtest.NewIDSequence()
	var inserted []Company

	seedling.MustRegisterTo(reg, seedling.Blueprint[Company]{
		Name:    "company",
		Table:   "companies",
		PKField: "ID",
		Defaults: func(*seedling.Scope) Company {
			return Company{Name: "test-company"}
		},
		Insert: func(_ context.Context, _ seedling.DBTX, v Company) (Company, error) {
			inserted = append(inserted, v)
			v.ID = ids.Next()
			return v, nil
		},
	})
	useTestRegistry(t, reg)

	plan := build[Company](t)

	// Act
	first, err := plan.InsertE(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}

	second, err := plan.InsertE(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}

	// Assert
	if len(inserted) != 2 {
		t.Fatalf("got len %d, want %d", len(inserted), 2)
	}
	want := Company{Name: "test-company"}
	if !reflect.DeepEqual(inserted[0], want) {
		t.Fatalf("got %v, want %v", inserted[0], want)
	}
	if !reflect.DeepEqual(inserted[1], want) {
		t.Fatalf("got %v, want %v", inserted[1], want)
	}
	if first.Root().ID == second.Root().ID {
		t.Fatalf("expected different IDs, got %v and %v", first.Root().ID, second.Root().ID)
	}
}

func TestInsertOne_With(t *testing.T) {
	// Arrange
	setupBlueprints(t)

	// Act
	task := insertOne[Task](t, nil,
		seedling.With(func(tk *Task) {
			tk.Title = "with-title"
			tk.Status = "in_progress"
		}),
	)

	// Assert
	if task.Title != "with-title" {
		t.Fatalf("got %v, want %v", task.Title, "with-title")
	}
	if task.Status != "in_progress" {
		t.Fatalf("got %v, want %v", task.Status, "in_progress")
	}
}

func TestInsertOne_UsesUncancelableTestingContextByDefault(t *testing.T) {
	// Arrange
	reg := seedlingtest.NewRegistry()
	ids := seedlingtest.NewIDSequence()
	var uncancelable bool
	inserters := seedlingtest.DefaultBasicInserters(ids)
	inserters.Company = func(ctx context.Context, db seedling.DBTX, v Company) (Company, error) {
		// The testing context is canceled before t.Cleanup functions run,
		// so the testing APIs insert with one that cannot be canceled.
		uncancelable = ctx.Done() == nil && ctx.Err() == nil
		v.ID = ids.Next()
		return v, nil
	}
	seedlingtest.RegisterBasic(t, reg, inserters)
	useTestRegistry(t, reg)

	// Act
	company := insertOne[Company](t, nil)

	// Assert
	if company.ID == 0 {
		t.Fatal("expected non-zero ID")
	}
	if !uncancelable {
		t.Fatal("expected the testing APIs to insert with an uncancelable context")
	}
}

func TestPlan_Insert_UsesUncancelableTestingContextByDefault(t *testing.T) {
	// Arrange
	reg := seedlingtest.NewRegistry()
	ids := seedlingtest.NewIDSequence()
	var uncancelable bool
	inserters := seedlingtest.DefaultBasicInserters(ids)
	inserters.Company = func(ctx context.Context, db seedling.DBTX, v Company) (Company, error) {
		// The testing context is canceled before t.Cleanup functions run,
		// so the testing APIs insert with one that cannot be canceled.
		uncancelable = ctx.Done() == nil && ctx.Err() == nil
		v.ID = ids.Next()
		return v, nil
	}
	seedlingtest.RegisterBasic(t, reg, inserters)
	useTestRegistry(t, reg)

	plan := build[Company](t)

	// Act
	result := plan.Insert(t, nil)

	// Assert
	if result.Root().ID == 0 {
		t.Fatal("expected non-zero ID")
	}
	if !uncancelable {
		t.Fatal("expected the testing APIs to insert with an uncancelable context")
	}
}

func TestBuildE_RejectsSequenceOptionsOutsideInsertMany(t *testing.T) {
	// Arrange
	setupBlueprints(t)

	tests := []struct {
		name string
		act  func() error
	}{
		{
			name: "seq",
			act: func() error {
				_, err := buildE[Company](t, seedling.Seq("Name", func(i int) string {
					return fmt.Sprintf("company-%d", i)
				}))
				return err
			},
		},
		{
			name: "seq_ref",
			act: func() error {
				_, err := buildE[Task](t, seedling.SeqRef("project", func(i int) []seedling.Option {
					return []seedling.Option{seedling.Set("Name", fmt.Sprintf("project-%d", i))}
				}))
				return err
			},
		},
		{
			name: "seq_use",
			act: func() error {
				_, err := buildE[Task](t, seedling.SeqUse("project", func(i int) Project {
					return Project{ID: i + 1}
				}))
				return err
			},
		},
		{
			name: "nested_ref_seq",
			act: func() error {
				_, err := buildE[Task](t, seedling.Ref("project", seedling.Seq("Name", func(i int) string {
					return fmt.Sprintf("project-%d", i)
				})))
				return err
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Act & Assert
			err := tt.act()

			if err == nil {
				t.Fatal("expected error")
			}
			if !errors.Is(err, seedling.ErrInvalidOption) {
				t.Fatalf("got %v, want %v", err, seedling.ErrInvalidOption)
			}
			if !strings.Contains(err.Error(), "InsertMany") {
				t.Fatalf("expected error containing %q, got %v", "InsertMany", err)
			}
		})
	}
}

func TestInsertMany_ResolvesNestedSequenceOptions(t *testing.T) {
	// Arrange
	reg := seedlingtest.NewRegistry()
	ids := seedlingtest.NewIDSequence()
	var projectNames []string
	inserters := seedlingtest.DefaultBasicInserters(ids)
	inserters.Project = func(ctx context.Context, db seedling.DBTX, v Project) (Project, error) {
		projectNames = append(projectNames, v.Name)
		v.ID = ids.Next()
		return v, nil
	}
	seedlingtest.RegisterBasic(t, reg, inserters)
	useTestRegistry(t, reg)

	// Act
	tasks := insertMany[Task](t, nil, 2,
		seedling.Ref("project", seedling.Seq("Name", func(i int) string {
			return fmt.Sprintf("project-%d", i)
		})),
	)

	// Assert
	if len(tasks) != 2 {
		t.Fatalf("got len %d, want %d", len(tasks), 2)
	}
	if !reflect.DeepEqual(projectNames, []string{"project-0", "project-1"}) {
		t.Fatalf("got %v, want %v", projectNames, []string{"project-0", "project-1"})
	}
}

func TestInsertMany_Seq(t *testing.T) {
	// Arrange
	setupBlueprints(t)

	// Act
	companies := insertMany[Company](t, nil, 3,
		seedling.Seq("Name", func(i int) string {
			return fmt.Sprintf("company-%d", i)
		}),
	)

	// Assert
	if len(companies) != 3 {
		t.Fatalf("got len %d, want %d", len(companies), 3)
	}
	for i, c := range companies {
		expected := fmt.Sprintf("company-%d", i)
		if c.Name != expected {
			t.Fatalf("companies[%d].Name: got %v, want %v", i, c.Name, expected)
		}
	}
}

func TestInsertMany_SeqWithDependencies(t *testing.T) {
	// Arrange
	setupBlueprints(t)

	// Act
	result, err := insertManyE[User](t.Context(), t, nil, 2,
		seedling.Seq("Name", func(i int) string {
			return fmt.Sprintf("user-%d", i)
		}),
	)
	if err != nil {
		t.Fatal(err)
	}

	// Assert
	// Seq only varies the roots, so the identical company dependency is still
	// shared and both users point at it.
	users := result.Roots()
	if len(users) != 2 {
		t.Fatalf("got %d users, want %d", len(users), 2)
	}
	names := []string{users[0].Name, users[1].Name}
	if !slices.Equal(names, []string{"user-0", "user-1"}) {
		t.Fatalf("got names %v, want %v", names, []string{"user-0", "user-1"})
	}
	companies := result.Nodes("company")
	if len(companies) != 1 {
		t.Fatalf("got %d companies, want 1 shared company", len(companies))
	}
	companyID := companies[0].Value().(Company).ID
	for i, user := range users {
		if companyID == 0 || user.CompanyID != companyID {
			t.Fatalf("users[%d].CompanyID = %d, want shared company ID %d", i, user.CompanyID, companyID)
		}
	}
}

func TestResult_DebugString(t *testing.T) {
	// Arrange
	setupBlueprints(t)
	plan := build[Task](t)

	// Act
	result := plan.Insert(t, nil)
	out := result.DebugString()
	t.Log(out)

	// Assert
	if !strings.Contains(out, "[inserted]") {
		t.Fatal("expected output to contain \"[inserted]\"")
	}
	if !strings.Contains(out, "ID=") {
		t.Fatal("expected output to contain \"ID=\"")
	}
}

func TestResult_DebugStringWithProvided(t *testing.T) {
	// Arrange
	setupBlueprints(t)
	company := insertOne[Company](t, nil)
	plan := build[User](t,
		seedling.Use("company", company),
	)

	// Act
	result := plan.Insert(t, nil)
	out := result.DebugString()
	t.Log(out)

	// Assert
	if !strings.Contains(out, "[provided]") {
		t.Fatal("expected output to contain \"[provided]\"")
	}
}

func TestAfterInsert(t *testing.T) {
	// Arrange
	setupBlueprints(t)
	var called bool
	var capturedCompany Company

	// Act
	company := insertOne[Company](t, nil,
		seedling.Set("Name", "after-insert-co"),
		seedling.AfterInsert(func(c Company, db seedling.DBTX) {
			called = true
			capturedCompany = c
		}),
	)

	// Assert
	if !called {
		t.Fatal("expected AfterInsert callback to be called")
	}
	if capturedCompany.ID != company.ID {
		t.Fatalf("got %v, want %v", capturedCompany.ID, company.ID)
	}
	if capturedCompany.Name != "after-insert-co" {
		t.Fatalf("got %v, want %v", capturedCompany.Name, "after-insert-co")
	}
}

func TestAfterInsert_WithDB(t *testing.T) {
	type dbMarker struct{ name string }
	boundDB := &dbMarker{name: "bound"}
	explicitDB := &dbMarker{name: "explicit"}

	tests := []struct {
		name    string
		boundDB seedling.DBTX
		callDB  seedling.DBTX
		want    *dbMarker
	}{
		{name: "explicit db", callDB: explicitDB, want: explicitDB},
		{name: "session-bound db", boundDB: boundDB, want: boundDB},
		{name: "explicit db overrides session-bound db", boundDB: boundDB, callDB: explicitDB, want: explicitDB},
	}

	// Session.InsertOne resolves the DB before running the plan, while a built
	// plan resolves its own bound DB, so both paths are covered.
	paths := []struct {
		name   string
		insert func(t *testing.T, sess seedling.Session[Company], db seedling.DBTX, opts ...seedling.Option)
	}{
		{
			name: "InsertOne",
			insert: func(t *testing.T, sess seedling.Session[Company], db seedling.DBTX, opts ...seedling.Option) {
				t.Helper()
				sess.InsertOne(t, db, opts...)
			},
		},
		{
			name: "Plan.Insert",
			insert: func(t *testing.T, sess seedling.Session[Company], db seedling.DBTX, opts ...seedling.Option) {
				t.Helper()
				sess.Build(t, opts...).Insert(t, db)
			},
		},
	}

	for _, tt := range tests {
		for _, path := range paths {
			t.Run(tt.name+"/"+path.name, func(t *testing.T) {
				// Arrange
				setupBlueprints(t)
				var afterInsertDBs, afterInsertEDBs []seedling.DBTX
				sess := session[Company](t).WithDB(tt.boundDB)

				// Act
				path.insert(t, sess, tt.callDB,
					seedling.AfterInsert(func(_ Company, db seedling.DBTX) {
						afterInsertDBs = append(afterInsertDBs, db)
					}),
					seedling.AfterInsertE(func(_ Company, db seedling.DBTX) error {
						afterInsertEDBs = append(afterInsertEDBs, db)
						return nil
					}),
				)

				// Assert
				for kind, got := range map[string][]seedling.DBTX{
					"AfterInsert":  afterInsertDBs,
					"AfterInsertE": afterInsertEDBs,
				} {
					if len(got) != 1 {
						t.Fatalf("%s called %d times, want 1", kind, len(got))
					}
					if got[0] != tt.want {
						t.Fatalf("%s got db %v, want %v (same pointer)", kind, got[0], tt.want)
					}
				}
			})
		}
	}
}

func TestAfterInsert_MultipleCallbacks(t *testing.T) {
	// Arrange
	setupBlueprints(t)
	var order []int

	// Act
	insertOne[Company](t, nil,
		seedling.AfterInsert(func(c Company, db seedling.DBTX) {
			order = append(order, 1)
		}),
		seedling.AfterInsert(func(c Company, db seedling.DBTX) {
			order = append(order, 2)
		}),
	)

	// Assert
	if !reflect.DeepEqual(order, []int{1, 2}) {
		t.Fatalf("got %v, want %v", order, []int{1, 2})
	}
}

func TestTrait(t *testing.T) {
	// Arrange
	setupBlueprints(t)
	adminTrait := seedling.InlineTrait(
		seedling.Set("Name", "admin-user"),
	)

	// Act
	user := insertOne[User](t, nil, adminTrait)

	// Assert
	if user.Name != "admin-user" {
		t.Fatalf("got %v, want %v", user.Name, "admin-user")
	}
}

func TestTrait_Combined(t *testing.T) {
	// Arrange
	setupBlueprints(t)
	urgentTrait := seedling.InlineTrait(
		seedling.Set("Status", "urgent"),
	)

	// Act
	task := insertOne[Task](t, nil,
		urgentTrait,
		seedling.Set("Title", "important task"),
	)

	// Assert
	if task.Status != "urgent" {
		t.Fatalf("got %v, want %v", task.Status, "urgent")
	}
	if task.Title != "important task" {
		t.Fatalf("got %v, want %v", task.Title, "important task")
	}
}

func TestTrait_Nested(t *testing.T) {
	// Arrange
	setupBlueprints(t)
	// Both values differ from the blueprint defaults, so each trait level is
	// observable on its own.
	baseTrait := seedling.InlineTrait(
		seedling.Set("Status", "blocked"),
	)
	fullTrait := seedling.InlineTrait(
		baseTrait,
		seedling.Set("Title", "nested-trait-title"),
	)

	// Act
	task := insertOne[Task](t, nil, fullTrait)

	// Assert
	if task.Status != "blocked" {
		t.Fatalf("got %v, want %v", task.Status, "blocked")
	}
	if task.Title != "nested-trait-title" {
		t.Fatalf("got %v, want %v", task.Title, "nested-trait-title")
	}
}

func TestResult_All(t *testing.T) {
	// Arrange
	setupBlueprints(t)
	plan := build[Task](t)

	// Act
	result := plan.Insert(t, nil)
	all := result.All()

	// Assert
	// Task blueprint creates: task (root), project, company (for project),
	// assignee/user, company (for user).
	counts := make(map[string]int, len(all))
	var task Task
	var project Project
	var user User
	var companyIDs []int
	for id, nr := range all {
		counts[nr.Name()]++
		switch v := nr.Value().(type) {
		case Task:
			task = v
		case Project:
			project = v
		case User:
			user = v
		case Company:
			if v.ID == 0 {
				t.Fatalf("node %q has zero company ID", id)
			}
			companyIDs = append(companyIDs, v.ID)
		default:
			t.Fatalf("node %q has unexpected value %T", id, v)
		}
	}
	wantCounts := map[string]int{"task": 1, "project": 1, "user": 1, "company": 2}
	if !maps.Equal(counts, wantCounts) {
		t.Fatalf("got blueprint counts %v, want %v", counts, wantCounts)
	}

	if task != result.Root() {
		t.Fatalf("task node = %+v, want root %+v", task, result.Root())
	}
	if project.ID == 0 || task.ProjectID != project.ID {
		t.Fatalf("task.ProjectID = %d, want project ID %d", task.ProjectID, project.ID)
	}
	if user.ID == 0 || task.AssigneeUserID != user.ID {
		t.Fatalf("task.AssigneeUserID = %d, want user ID %d", task.AssigneeUserID, user.ID)
	}
	slices.Sort(companyIDs)
	branchCompanyIDs := []int{project.CompanyID, user.CompanyID}
	slices.Sort(branchCompanyIDs)
	if companyIDs[0] == companyIDs[1] || !slices.Equal(companyIDs, branchCompanyIDs) {
		t.Fatalf("got company IDs %v, want one distinct company per branch %v", companyIDs, branchCompanyIDs)
	}
}

func TestPlan_Validate(t *testing.T) {
	// Arrange
	setupBlueprints(t)

	// Act
	plan := build[Task](t)

	// Assert
	if err := plan.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestPlan_Validate_Simple(t *testing.T) {
	// Arrange
	setupBlueprints(t)

	// Act
	plan := build[Company](t)

	// Assert
	if err := plan.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestResult_All_ContainsRoot(t *testing.T) {
	// Arrange
	setupBlueprints(t)
	plan := build[Company](t)

	// Act
	result := plan.Insert(t, nil)
	all := result.All()

	// Assert
	if len(all) != 1 {
		t.Fatalf("got len %d, want %d", len(all), 1)
	}

	// The single node should be the company.
	for _, nr := range all {
		if nr.Name() != "company" {
			t.Fatalf("got %v, want %v", nr.Name(), "company")
		}
		company := nr.Value().(Company)
		if company.ID == 0 {
			t.Fatal("expected non-zero ID")
		}
	}
}

func TestInsertOne_HasManyAutoExpand(t *testing.T) {
	// Arrange
	setupHasManyBlueprints(t)
	plan := build[Department](t)

	// Act
	result := plan.Insert(t, nil)
	department := result.Root()

	// Assert
	if department.ID == 0 {
		t.Fatal("expected non-zero ID")
	}

	all := result.All()
	if len(all) != 3 {
		t.Fatalf("got len %d, want %d", len(all), 3)
	}

	employeeCount := 0
	for _, node := range all {
		if node.Name() != "employee" {
			continue
		}
		employeeCount++
		employee := node.Value().(Employee)
		if employee.ID == 0 {
			t.Fatal("expected non-zero employee ID")
		}
		if employee.DepartmentID != department.ID {
			t.Fatalf("got %v, want %v", employee.DepartmentID, department.ID)
		}
	}
	if employeeCount != 2 {
		t.Fatalf("got %v, want %v", employeeCount, 2)
	}
}

type employeeAssignment struct {
	ID         int
	EmployeeID int
}

func TestInsertOne_BelongsToParentWithHasManyBackReference(t *testing.T) {
	// Arrange: assignment -> employee -> department -> employees. The
	// department's generated employees bind back to it, so the graph is finite
	// and must not be rejected as a cycle.
	setupHasManyBlueprints(t)
	seedling.MustRegisterTo(getTestRegistry(t), seedling.Blueprint[employeeAssignment]{
		Name:    "assignment",
		Table:   "assignments",
		PKField: "ID",
		Relations: []seedling.Relation{
			{Name: "employee", Kind: seedling.BelongsTo, LocalField: "EmployeeID", RefBlueprint: "employee"},
		},
		Insert: func(_ context.Context, _ seedling.DBTX, v employeeAssignment) (employeeAssignment, error) {
			v.ID = nextID()
			return v, nil
		},
	})

	// Act
	result, err := session[employeeAssignment](t).InsertOneE(t.Context(), nil)
	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if got := len(result.All()); got != 5 {
		t.Fatalf("got %d nodes, want %d", got, 5)
	}
	department, ok := result.Node("department")
	if !ok {
		t.Fatal("expected department node")
	}
	departmentID := department.Value().(Department).ID
	employees := result.Nodes("employee")
	if len(employees) != 3 {
		t.Fatalf("got %d employees, want %d", len(employees), 3)
	}
	for _, node := range employees {
		if got := node.Value().(Employee).DepartmentID; got != departmentID {
			t.Fatalf("employee DepartmentID = %d, want %d", got, departmentID)
		}
	}
}

func TestHasMany_RejectsUseOrRefOnBackReference(t *testing.T) {
	// Arrange
	tests := []struct {
		name   string
		option seedling.Option
		want   string
	}{
		{
			name:   "use",
			option: seedling.Ref("employees", seedling.Use("department", Department{ID: 99})),
			want:   "Use",
		},
		{
			name:   "ref",
			option: seedling.Ref("employees", seedling.Ref("department", seedling.Set("Name", "custom"))),
			want:   "Ref",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setupHasManyBlueprints(t)

			// Act
			_, err := buildE[Department](t, tt.option)

			// Assert
			if !errors.Is(err, seedling.ErrInvalidOption) {
				t.Fatalf("got %v, want %v", err, seedling.ErrInvalidOption)
			}
			if !strings.Contains(err.Error(), `relation "department" on blueprint "employee" is bound`) || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error %q does not describe the bound relation and %s", err, tt.want)
			}
		})
	}
}

func TestRef_HasManyAppliesToAllChildren(t *testing.T) {
	// Arrange
	setupHasManyBlueprints(t)
	plan := build[Department](t,
		seedling.Ref("employees", seedling.Set("Name", "custom-employee")),
	)

	// Act
	result := plan.Insert(t, nil)

	// Assert
	employees := result.Nodes("employee")
	if len(employees) != 2 {
		t.Fatalf("got %d employees, want %d", len(employees), 2)
	}
	for i, node := range employees {
		employee := node.Value().(Employee)
		if employee.Name != "custom-employee" {
			t.Fatalf("employee[%d] Name mismatch: got %v, want %v", i, employee.Name, "custom-employee")
		}
	}
}

func TestRef_OptionalHasManyExpandsRelation(t *testing.T) {
	// Arrange
	setupOptionalHasManyBlueprints(t)
	plan := build[Department](t,
		seedling.Ref("employees", seedling.Set("Name", "custom-employee")),
	)

	// Act
	result := plan.Insert(t, nil)

	// Assert
	employeeCount := 0
	for id, node := range result.All() {
		if node.Name() != "employee" {
			continue
		}
		employeeCount++
		employee := node.Value().(Employee)
		if employee.Name != "custom-employee" {
			t.Fatalf("%s Name mismatch: got %v, want %v", id, employee.Name, "custom-employee")
		}
	}
	if employeeCount != 2 {
		t.Fatalf("got %v, want %v", employeeCount, 2)
	}
}

func TestResult_DebugString_HasMany(t *testing.T) {
	// Arrange
	setupHasManyBlueprints(t)
	plan := build[Department](t)

	// Act
	result := plan.Insert(t, nil)
	out := result.DebugString()

	// Assert
	// Unlike the plan tree, the result tree marks each generated child as
	// inserted and shows its primary key.
	employees := result.Nodes("employee")
	if len(employees) != 2 {
		t.Fatalf("got %d employees, want %d", len(employees), 2)
	}
	if got := strings.Count(out, "employee [inserted] ID="); got != 2 {
		t.Fatalf("got %d inserted employee lines, want 2 in:\n%s", got, out)
	}
	wantLines := make([]string, 0, 1+len(employees))
	wantLines = append(wantLines, fmt.Sprintf("department [inserted] ID=%d\n", result.Root().ID))
	for _, node := range employees {
		wantLines = append(wantLines, fmt.Sprintf("employee [inserted] ID=%d\n", node.Value().(Employee).ID))
	}
	for _, line := range wantLines {
		if !strings.Contains(out, line) {
			t.Fatalf("expected output to contain %q, got:\n%s", line, out)
		}
	}
}

func TestUseOnHasManyRelation(t *testing.T) {
	// Arrange
	setupHasManyBlueprints(t)

	// Act
	_, err := buildE[Department](t,
		seedling.Use("employees", []Employee{{ID: 1, Name: "existing"}}),
	)

	// Assert
	if !errors.Is(err, seedling.ErrInvalidOption) {
		t.Fatalf("got %v, want %v", err, seedling.ErrInvalidOption)
	}
}

func TestUse_PointerValueNormalizedForNodeAs(t *testing.T) {
	// Arrange
	setupBlueprints(t)
	company := insertOne[Company](t, nil, seedling.Set("Name", "ptr-company"))
	plan := build[User](t,
		seedling.Use("company", &company),
	)

	// Act
	result := plan.Insert(t, nil)

	// Assert: NodeAs[Company] must succeed even though a *Company was passed to Use.
	got, ok, err := seedling.NodeAs[Company](result, "company")
	if err != nil {
		t.Fatalf("NodeAs[Company] returned error: %v", err)
	}
	if !ok {
		t.Fatal("expected company node in result")
	}
	if got.Name != "ptr-company" {
		t.Fatalf("got %v, want %v", got.Name, "ptr-company")
	}
}

func TestInsertOne_CompositePKBelongsTo(t *testing.T) {
	// Arrange
	setupCompositePKBlueprints(t)
	plan := build[Deployment](t)
	if err := plan.Validate(); err != nil {
		t.Fatal(err)
	}

	// Act
	result := plan.Insert(t, nil)
	deployment := result.Root()

	// Assert
	if deployment.ID == 0 {
		t.Fatal("expected non-zero ID")
	}
	if deployment.RegionCode == "" {
		t.Fatal("expected RegionCode to be set from composite parent PK")
	}
	if deployment.RegionNumber == 0 {
		t.Fatal("expected RegionNumber to be set from composite parent PK")
	}

	regionNode, ok := result.Node("region")
	if !ok {
		t.Fatal("expected region node in result")
	}
	region := regionNode.Value().(Region)
	if region.Code != deployment.RegionCode {
		t.Fatalf("got %v, want %v", deployment.RegionCode, region.Code)
	}
	if region.Number != deployment.RegionNumber {
		t.Fatalf("got %v, want %v", deployment.RegionNumber, region.Number)
	}
}

func TestInsertOne_ManyToManyAutoExpand(t *testing.T) {
	// Arrange
	setupManyToManyBlueprints(t)
	plan := build[Article](t)
	if err := plan.Validate(); err != nil {
		t.Fatal(err)
	}

	// Act
	result := plan.Insert(t, nil)
	article := result.Root()

	// Assert
	if article.ID == 0 {
		t.Fatal("expected non-zero ID")
	}

	all := result.All()
	var tags []Tag
	var joins []ArticleTag
	for _, node := range all {
		switch node.Name() {
		case "tag":
			tags = append(tags, node.Value().(Tag))
		case "article_tag":
			joins = append(joins, node.Value().(ArticleTag))
		}
	}
	if len(tags) != 2 {
		t.Fatalf("got len %d, want %d", len(tags), 2)
	}
	if len(joins) != 2 {
		t.Fatalf("got len %d, want %d", len(joins), 2)
	}

	tagIDs := make(map[int]bool, len(tags))
	for _, tag := range tags {
		if tag.ID == 0 {
			t.Fatal("expected non-zero tag ID")
		}
		tagIDs[tag.ID] = true
	}
	for _, join := range joins {
		if join.ArticleID != article.ID {
			t.Fatalf("got %v, want %v", join.ArticleID, article.ID)
		}
		if !tagIDs[join.TagID] {
			t.Fatalf("join.TagID = %d does not match any generated tag", join.TagID)
		}
	}
}

func TestRef_ManyToManyAppliesToChildren(t *testing.T) {
	// Arrange
	setupManyToManyBlueprints(t)
	plan := build[Article](t,
		seedling.Ref("tags", seedling.Set("Name", "custom-tag")),
	)

	// Act
	result := plan.Insert(t, nil)

	// Assert
	tagCount := 0
	for _, node := range result.All() {
		if node.Name() != "tag" {
			continue
		}
		tagCount++
		tag := node.Value().(Tag)
		if tag.Name != "custom-tag" {
			t.Fatalf("got %v, want %v", tag.Name, "custom-tag")
		}
	}
	if tagCount != 2 {
		t.Fatalf("got %v, want %v", tagCount, 2)
	}
}

func TestRef_OptionalManyToManyExpandsRelation(t *testing.T) {
	// Arrange
	setupOptionalManyToManyBlueprints(t)
	plan := build[Article](t,
		seedling.Ref("tags", seedling.Set("Name", "custom-tag")),
	)

	// Act
	result := plan.Insert(t, nil)

	// Assert
	tagCount := 0
	for _, node := range result.All() {
		if node.Name() != "tag" {
			continue
		}
		tagCount++
		tag := node.Value().(Tag)
		if tag.Name != "custom-tag" {
			t.Fatalf("got %v, want %v", tag.Name, "custom-tag")
		}
	}
	if tagCount != 2 {
		t.Fatalf("got %v, want %v", tagCount, 2)
	}
}

// ctxKey is a custom context key for testing.
type ctxKey struct{}

func registerContextCompany(tb testing.TB, captured *context.Context) {
	tb.Helper()
	reg := seedlingtest.NewRegistry()
	ids := seedlingtest.NewIDSequence()
	useTestRegistry(tb, reg)

	seedling.MustRegisterTo(reg, seedling.Blueprint[Company]{
		Name:    "company",
		Table:   "companies",
		PKField: "ID",
		Defaults: func(*seedling.Scope) Company {
			return Company{Name: "ctx-test"}
		},
		Insert: func(ctx context.Context, db seedling.DBTX, v Company) (Company, error) {
			*captured = ctx
			v.ID = ids.Next()
			return v, nil
		},
	})
}

func TestContextPropagation_InsertPaths(t *testing.T) {
	// Arrange
	tests := []struct {
		name string
		want string
		run  func(t *testing.T, ctx context.Context)
	}{
		{
			name: "insert one",
			want: "hello",
			run: func(t *testing.T, ctx context.Context) {
				t.Helper()
				insertOne[Company](t, nil, seedling.WithContext(ctx))
			},
		},
		{
			name: "build insert",
			want: "world",
			run: func(t *testing.T, ctx context.Context) {
				t.Helper()
				build[Company](t, seedling.WithContext(ctx)).Insert(t, nil)
			},
		},
		{
			name: "insert e",
			want: "explicit",
			run: func(t *testing.T, ctx context.Context) {
				t.Helper()
				plan := build[Company](t)
				_, err := plan.InsertE(ctx, nil)
				if err != nil {
					t.Fatal(err)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			var capturedCtx context.Context
			registerContextCompany(t, &capturedCtx)
			ctx := context.WithValue(t.Context(), ctxKey{}, tt.want)

			// Act
			tt.run(t, ctx)

			// Assert
			if capturedCtx == nil {
				t.Fatal("expected context to be captured")
			}
			val, ok := capturedCtx.Value(ctxKey{}).(string)
			if !ok {
				t.Fatal("expected context value to be a string")
			}
			if val != tt.want {
				t.Fatalf("got %v, want %v", val, tt.want)
			}
		})
	}
}

func TestInsertMany_CountValidation(t *testing.T) {
	// Arrange
	tests := []struct {
		name    string
		run     func(t *testing.T) (int, error)
		wantLen int
		wantErr error
	}{
		{
			name: "insert many e rejects negative one",
			run: func(t *testing.T) (int, error) {
				t.Helper()
				result, err := insertManyE[Company](t.Context(), t, nil, -1)
				return result.Len(), err
			},
			wantErr: seedling.ErrInvalidOption,
		},
		{
			name: "insert many e rejects large negative",
			run: func(t *testing.T) (int, error) {
				t.Helper()
				result, err := insertManyE[Company](t.Context(), t, nil, -100)
				return result.Len(), err
			},
			wantErr: seedling.ErrInvalidOption,
		},
		{
			name: "insert many e allows zero",
			run: func(t *testing.T) (int, error) {
				t.Helper()
				result, err := insertManyE[Company](t.Context(), t, nil, 0)
				return result.Len(), err
			},
			wantLen: 0,
		},
		{
			name: "insert many allows zero",
			run: func(t *testing.T) (int, error) {
				t.Helper()
				result := insertMany[Company](t, nil, 0)
				return len(result), nil
			},
			wantLen: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			setupBlueprints(t)

			// Act
			gotLen, err := tt.run(t)

			// Assert
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("got %v, want %v", err, tt.wantErr)
			}
			if gotLen != tt.wantLen {
				t.Fatalf("got %v, want %v", gotLen, tt.wantLen)
			}
		})
	}
}

func TestPlanInsertE_ReusedAfterInsertSharesClosureState(t *testing.T) {
	// Arrange
	setupBlueprints(t)

	var seen []int
	plan := build[Company](t,
		seedling.AfterInsert(func(c Company, db seedling.DBTX) {
			seen = append(seen, c.ID)
		}),
	)

	// Act
	first := plan.Insert(t, nil).Root()
	second := plan.Insert(t, nil).Root()

	// Assert
	if len(seen) != 2 {
		t.Fatalf("got %d callback calls, want 2", len(seen))
	}
	if seen[0] != first.ID {
		t.Fatalf("got first callback ID %d, want %d", seen[0], first.ID)
	}
	if seen[1] != second.ID {
		t.Fatalf("got second callback ID %d, want %d", seen[1], second.ID)
	}
}

// Diamond: Task depends on both Project and User.
// Both Project and User depend on Company.
// Without Use(), each gets its own Company (no reuse).
// With Use(), both share the same Company.

func TestDiamondDependency_NoReuse(t *testing.T) {
	// Arrange
	setupBlueprints(t)
	plan := build[Task](t)

	// Act
	result := plan.Insert(t, nil)

	// Assert
	var companyIDs []int
	for _, node := range result.All() {
		if node.Name() != "company" {
			continue
		}
		c := node.Value().(Company)
		companyIDs = append(companyIDs, c.ID)
	}

	if len(companyIDs) != 2 {
		t.Fatalf("expected 2 separate companies in diamond (no reuse), got %d", len(companyIDs))
	}
	if companyIDs[0] == companyIDs[1] {
		t.Fatalf("expected different Company IDs without Use(), got %v and %v", companyIDs[0], companyIDs[1])
	}
}

func TestDiamondDependency_WithReuse(t *testing.T) {
	// Arrange
	setupBlueprints(t)
	sharedCompany := insertOne[Company](t, nil,
		seedling.Set("Name", "shared-diamond-co"),
	)

	plan := build[Task](t,
		seedling.Ref("project",
			seedling.Use("company", sharedCompany),
		),
		seedling.Ref("assignee",
			seedling.Use("company", sharedCompany),
		),
	)

	// Act
	result := plan.Insert(t, nil)

	// Assert
	task := result.Root()
	if task.ID == 0 {
		t.Fatal("expected non-zero ID")
	}

	projectNode, ok := result.Node("project")
	if !ok {
		t.Fatal("expected project node")
	}
	project := projectNode.Value().(Project)
	if project.CompanyID != sharedCompany.ID {
		t.Fatalf("got %v, want %v", project.CompanyID, sharedCompany.ID)
	}

	var user User
	for _, node := range result.All() {
		if node.Name() == "user" {
			user = node.Value().(User)
			break
		}
	}
	if user.CompanyID != sharedCompany.ID {
		t.Fatalf("got %v, want %v", user.CompanyID, sharedCompany.ID)
	}
}

func registerPtrModel(tb testing.TB, defaults func(*seedling.Scope) PtrModel) {
	tb.Helper()
	reg := seedlingtest.NewRegistry()
	ids := seedlingtest.NewIDSequence()
	useTestRegistry(tb, reg)

	seedling.MustRegisterTo(reg, seedling.Blueprint[PtrModel]{
		Name:     "ptr_model",
		Table:    "ptr_models",
		PKField:  "ID",
		Defaults: defaults,
		Insert: func(ctx context.Context, db seedling.DBTX, v PtrModel) (PtrModel, error) {
			v.ID = ids.Next()
			return v, nil
		},
	})
}

func registerInterfaceModel(tb testing.TB, defaults func(*seedling.Scope) InterfaceModel) {
	tb.Helper()
	reg := seedlingtest.NewRegistry()
	ids := seedlingtest.NewIDSequence()
	useTestRegistry(tb, reg)

	seedling.MustRegisterTo(reg, seedling.Blueprint[InterfaceModel]{
		Name:     "interface_model",
		Table:    "interface_models",
		PKField:  "ID",
		Defaults: defaults,
		Insert: func(ctx context.Context, db seedling.DBTX, v InterfaceModel) (InterfaceModel, error) {
			v.ID = ids.Next()
			return v, nil
		},
	})
}

func TestPtrModel_FieldOptions(t *testing.T) {
	// Arrange
	tests := []struct {
		name string
		run  func(t *testing.T)
	}{
		{
			name: "uses defaults",
			run: func(t *testing.T) {
				t.Helper()
				// Arrange
				defaultName := "ptr-default"
				registerPtrModel(t, func(*seedling.Scope) PtrModel {
					return PtrModel{Name: &defaultName}
				})

				// Act
				m := insertOne[PtrModel](t, nil)

				// Assert
				if m.ID == 0 {
					t.Fatal("expected non-zero ID")
				}
				if m.Name == nil {
					t.Fatal("expected non-nil")
				}
				if *m.Name != "ptr-default" {
					t.Fatalf("got %v, want %v", *m.Name, "ptr-default")
				}
				if m.Optional != nil {
					t.Fatalf("expected nil, got %v", m.Optional)
				}
			},
		},
		{
			name: "set pointer",
			run: func(t *testing.T) {
				t.Helper()
				// Arrange
				registerPtrModel(t, func(*seedling.Scope) PtrModel { return PtrModel{} })
				customName := "custom-ptr"

				// Act
				m := insertOne[PtrModel](t, nil, seedling.Set("Name", &customName))

				// Assert
				if m.Name == nil {
					t.Fatal("expected non-nil")
				}
				if *m.Name != "custom-ptr" {
					t.Fatalf("got %v, want %v", *m.Name, "custom-ptr")
				}
			},
		},
		{
			name: "with function",
			run: func(t *testing.T) {
				t.Helper()
				// Arrange
				registerPtrModel(t, func(*seedling.Scope) PtrModel { return PtrModel{} })
				opt := 42

				// Act
				m := insertOne[PtrModel](t, nil,
					seedling.With(func(p *PtrModel) {
						name := "with-ptr"
						p.Name = &name
						p.Optional = &opt
					}),
				)

				// Assert
				if m.Name == nil {
					t.Fatal("expected non-nil")
				}
				if *m.Name != "with-ptr" {
					t.Fatalf("got %v, want %v", *m.Name, "with-ptr")
				}
				if m.Optional == nil {
					t.Fatal("expected non-nil")
				}
				if *m.Optional != 42 {
					t.Fatalf("got %v, want %v", *m.Optional, 42)
				}
			},
		},
		{
			name: "insert many with seq",
			run: func(t *testing.T) {
				t.Helper()
				// Arrange
				registerPtrModel(t, func(*seedling.Scope) PtrModel { return PtrModel{} })

				// Act
				models := insertMany[PtrModel](t, nil, 3,
					seedling.Seq("Name", func(i int) *string {
						s := fmt.Sprintf("ptr-%d", i)
						return &s
					}),
				)

				// Assert
				if len(models) != 3 {
					t.Fatalf("got len %d, want %d", len(models), 3)
				}
				for i, m := range models {
					expected := fmt.Sprintf("ptr-%d", i)
					if m.Name == nil {
						t.Fatalf("models[%d].Name: expected non-nil", i)
					}
					if *m.Name != expected {
						t.Fatalf("models[%d].Name: got %v, want %v", i, *m.Name, expected)
					}
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, tt.run)
	}
}

func TestInterfaceModel_FieldOptions(t *testing.T) {
	// Arrange
	tests := []struct {
		name string
		run  func(t *testing.T)
	}{
		{
			name: "uses defaults",
			run: func(t *testing.T) {
				t.Helper()
				// Arrange
				registerInterfaceModel(t, func(*seedling.Scope) InterfaceModel {
					return InterfaceModel{Name: "iface-default", Metadata: map[string]any{"key": "value"}}
				})

				// Act
				m := insertOne[InterfaceModel](t, nil)

				// Assert
				if m.ID == 0 {
					t.Fatal("expected non-zero ID")
				}
				md, ok := m.Metadata.(map[string]any)
				if !ok {
					t.Fatalf("expected map[string]any, got %T", m.Metadata)
				}
				if md["key"] != "value" {
					t.Fatalf("got %v, want %v", md["key"], "value")
				}
			},
		},
		{
			name: "set nil",
			run: func(t *testing.T) {
				t.Helper()
				// Arrange
				registerInterfaceModel(t, func(*seedling.Scope) InterfaceModel {
					return InterfaceModel{Name: "iface-nil", Metadata: "initial"}
				})

				// Act
				m := insertOne[InterfaceModel](t, nil, seedling.Set("Metadata", nil))

				// Assert
				if m.Metadata != nil {
					t.Fatalf("expected nil, got %v", m.Metadata)
				}
			},
		},
		{
			name: "set override",
			run: func(t *testing.T) {
				t.Helper()
				// Arrange
				registerInterfaceModel(t, func(*seedling.Scope) InterfaceModel {
					return InterfaceModel{Name: "iface-override"}
				})

				// Act
				m := insertOne[InterfaceModel](t, nil, seedling.Set("Metadata", []int{1, 2, 3}))

				// Assert
				slice, ok := m.Metadata.([]int)
				if !ok {
					t.Fatalf("expected []int, got %T", m.Metadata)
				}
				if len(slice) != 3 {
					t.Fatalf("got len %d, want %d", len(slice), 3)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, tt.run)
	}
}

func TestGenerate_WithSeed(t *testing.T) {
	// Arrange
	setupBlueprints(t)
	// Draw several values so that two generators cannot agree by chance.
	draw := func(r *rand.Rand) string {
		return fmt.Sprintf("company-%x-%x-%x-%x", r.Uint64(), r.Uint64(), r.Uint64(), r.Uint64())
	}
	gen := seedling.Generate(func(r *rand.Rand, c *Company) {
		c.Name = draw(r)
	})
	// A single record seeded with WithSeed(seed) draws from
	// rand.NewPCG(seed, seed^goldenGamma), so a seed keeps its values.
	const goldenGamma uint64 = 0x9e3779b97f4a7c15
	want := draw(rand.New(rand.NewPCG(42, 42^goldenGamma)))

	// Act
	first := insertOne[Company](t, nil, seedling.WithSeed(42), gen)
	second := insertOne[Company](t, nil, seedling.WithSeed(42), gen)
	other := insertOne[Company](t, nil, seedling.WithSeed(43), gen)

	// Assert
	if first.Name != want {
		t.Fatalf("got %v, want %v", first.Name, want)
	}
	if second.Name != first.Name {
		t.Fatalf("expected deterministic generated names: got %v and %v", first.Name, second.Name)
	}
	if other.Name == first.Name {
		t.Fatalf("expected seeds 42 and 43 to generate different names, both got %v", first.Name)
	}
}

func TestGenerate_WithSeedReusedAcrossInserts(t *testing.T) {
	// Arrange
	setupBlueprints(t)
	seeded := seedling.InlineTrait(
		seedling.WithSeed(7),
		seedling.Generate(func(r *rand.Rand, c *Company) {
			c.Name = fmt.Sprintf("company-%x", r.Uint64())
		}),
	)

	// Act
	first := insertOne[Company](t, nil, seeded)
	second := insertOne[Company](t, nil, seeded)

	// Assert
	if first.Name != second.Name {
		t.Fatalf("a reused WithSeed option drew %q and then %q, want the same seeded value", first.Name, second.Name)
	}
}

func TestGenerate_WithSeedSharedAcrossGoroutines(t *testing.T) {
	// Arrange
	setupBlueprints(t)
	sess := session[Company](t)
	opts := []seedling.Option{
		seedling.WithSeed(7),
		seedling.Generate(func(r *rand.Rand, c *Company) {
			c.Name = fmt.Sprintf("company-%x", r.Uint64())
		}),
	}
	const workers = 8
	names := make([]string, workers)

	// Act
	var wg sync.WaitGroup
	for i := range workers {
		wg.Go(func() {
			plan, err := sess.BuildE(opts...)
			if err != nil {
				t.Error(err)
				return
			}
			result, err := plan.InsertE(t.Context(), nil)
			if err != nil {
				t.Error(err)
				return
			}
			names[i] = result.Root().Name
		})
	}
	wg.Wait()

	// Assert
	for i, name := range names {
		if name != names[0] {
			t.Fatalf("goroutine %d drew %q, goroutine 0 drew %q, want the same seeded value", i, name, names[0])
		}
	}
}

func TestGenerate_WithSeedInsertMany(t *testing.T) {
	// Arrange
	setupBlueprints(t)
	opts := []seedling.Option{
		seedling.WithSeed(7),
		seedling.Generate(func(r *rand.Rand, c *Company) {
			c.Name = fmt.Sprintf("company-%x", r.Uint64())
		}),
	}

	// Act
	first := insertMany[Company](t, nil, 3, opts...)
	again := insertMany[Company](t, nil, 3, opts...)

	// Assert
	seen := make(map[string]bool)
	for i, c := range first {
		if seen[c.Name] {
			t.Fatalf("record %d repeated the generated name %q", i, c.Name)
		}
		seen[c.Name] = true
		if again[i].Name != c.Name {
			t.Fatalf("record %d drew %q and then %q, want the same seeded value", i, c.Name, again[i].Name)
		}
	}
	if single := insertOne[Company](t, nil, opts...); single.Name != first[0].Name {
		t.Fatalf("InsertOne drew %q, want the first InsertMany record's %q", single.Name, first[0].Name)
	}
}

func TestPlan_DryRunString(t *testing.T) {
	// Arrange
	setupBlueprints(t)

	// Act
	plan := build[Task](t)
	out := plan.DryRunString()
	t.Log(out)

	// Assert
	if !strings.Contains(out, "Step 1:") {
		t.Fatalf("expected Step 1, got:\n%s", out)
	}
	if !strings.Contains(out, "INSERT INTO") {
		t.Fatalf("expected INSERT INTO, got:\n%s", out)
	}
	if !strings.Contains(out, "SET") {
		t.Fatalf("expected SET for FK bindings, got:\n%s", out)
	}
	// Task depends on project and user, so there should be at least 3 steps
	if !strings.Contains(out, "Step 3:") {
		t.Fatalf("expected at least 3 steps, got:\n%s", out)
	}
}

func TestWithInsertLog(t *testing.T) {
	// Arrange
	setupBlueprints(t)

	var logs []seedling.InsertLog
	logFn := seedling.WithInsertLog(func(log seedling.InsertLog) {
		logs = append(logs, log)
	})

	// Act
	plan := build[Task](t, logFn)
	plan.Insert(t, nil)

	// Assert
	if len(logs) == 0 {
		t.Fatal("expected at least one log entry")
	}

	// Verify steps are sequential.
	for i, log := range logs {
		if log.Step != i+1 {
			t.Errorf("log[%d].Step = %d, want %d", i, log.Step, i+1)
		}
	}

	// The last step should be the root (task).
	last := logs[len(logs)-1]
	if last.Blueprint != "task" {
		t.Errorf("expected last step to be task, got %q", last.Blueprint)
	}
	if len(last.FKBindings) == 0 {
		t.Error("expected task to have FK bindings")
	}

	// Verify FK bindings have values.
	for _, fk := range last.FKBindings {
		if fk.Value == nil {
			t.Errorf("expected FK %s to have a value", fk.ChildField)
		}
	}
}

func TestWithInsertLog_ProvidedNode(t *testing.T) {
	// Arrange
	setupBlueprints(t)

	company := insertOne[Company](t, nil)

	var logs []seedling.InsertLog
	logFn := seedling.WithInsertLog(func(log seedling.InsertLog) {
		logs = append(logs, log)
	})

	// Act
	insertOne[User](t, nil, seedling.Use("company", company), logFn)

	// Assert
	var foundProvided bool
	for _, log := range logs {
		if log.Blueprint == "company" && log.Provided {
			foundProvided = true
		}
	}
	if !foundProvided {
		t.Error("expected a provided (skipped) log entry for company")
	}
}

// --- When (conditional relation expansion) ---

func TestWhen_OptionDecidesRequiredRelation(t *testing.T) {
	// assignee is required, so it would be expanded without When. The
	// predicate sees the value after Set and decides on its own whether the
	// relation is expanded, while project is always created.
	tests := []struct {
		name         string
		status       string
		wantAssignee bool
	}{
		{name: "true expands relation", status: "assigned", wantAssignee: true},
		{name: "false skips relation", status: "unassigned", wantAssignee: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			setupBlueprints(t)
			var seenStatuses []string

			// Act
			result := session[Task](t).InsertOne(t, nil,
				seedling.Set("Status", tt.status),
				seedling.When("assignee", func(task Task) bool {
					seenStatuses = append(seenStatuses, task.Status)
					return task.Status == "assigned"
				}),
			)
			task := result.Root()

			// Assert
			if !slices.Equal(seenStatuses, []string{tt.status}) {
				t.Fatalf("predicate saw statuses %v, want %v", seenStatuses, []string{tt.status})
			}
			_, hasAssignee := result.Node("user")
			if hasAssignee != tt.wantAssignee || (task.AssigneeUserID != 0) != tt.wantAssignee {
				t.Fatalf("assignee node present = %v, AssigneeUserID = %d, want expanded = %v", hasAssignee, task.AssigneeUserID, tt.wantAssignee)
			}
			if task.ProjectID == 0 {
				t.Fatal("expected ProjectID to be populated")
			}
		})
	}
}

func TestWhen_OptionExpandsOptionalRelationWhenTrue(t *testing.T) {
	// Arrange
	setupOptionalBelongsToBlueprints(t)

	// Act
	user := insertOne[User](t, nil,
		seedling.Set("Name", "expand-company"),
		seedling.When("company", func(u User) bool {
			return u.Name == "expand-company"
		}),
	)

	// Assert
	if user.CompanyID == 0 {
		t.Fatal("expected CompanyID to be populated when When returns true")
	}
}

func TestWhen_BlueprintLevelPredicate(t *testing.T) {
	// Arrange: register Task with a blueprint-level When on assignee
	ids := seedlingtest.NewIDSequence()
	reg := seedling.NewRegistry()
	seedling.MustRegisterTo(reg, seedling.Blueprint[Company]{
		Name: "company", Table: "companies", PKField: "ID",
		Defaults: func(*seedling.Scope) Company { return Company{Name: "test-company"} },
		Insert: func(ctx context.Context, db seedling.DBTX, v Company) (Company, error) {
			v.ID = ids.Next()
			return v, nil
		},
	})
	seedling.MustRegisterTo(reg, seedling.Blueprint[User]{
		Name: "user", Table: "users", PKField: "ID",
		Defaults: func(*seedling.Scope) User { return User{Name: "test-user"} },
		Relations: []seedling.Relation{
			{Name: "company", Kind: seedling.BelongsTo, LocalField: "CompanyID", RefBlueprint: "company"},
		},
		Insert: func(ctx context.Context, db seedling.DBTX, v User) (User, error) {
			v.ID = ids.Next()
			return v, nil
		},
	})
	seedling.MustRegisterTo(reg, seedling.Blueprint[Project]{
		Name: "project", Table: "projects", PKField: "ID",
		Defaults: func(*seedling.Scope) Project { return Project{Name: "test-project"} },
		Relations: []seedling.Relation{
			{Name: "company", Kind: seedling.BelongsTo, LocalField: "CompanyID", RefBlueprint: "company"},
		},
		Insert: func(ctx context.Context, db seedling.DBTX, v Project) (Project, error) {
			v.ID = ids.Next()
			return v, nil
		},
	})
	seedling.MustRegisterTo(reg, seedling.Blueprint[Task]{
		Name: "task", Table: "tasks", PKField: "ID",
		Defaults: func(*seedling.Scope) Task { return Task{Title: "test-task", Status: "open"} },
		Relations: []seedling.Relation{
			{Name: "project", Kind: seedling.BelongsTo, LocalField: "ProjectID", RefBlueprint: "project"},
			{
				Name: "assignee", Kind: seedling.BelongsTo, LocalField: "AssigneeUserID", RefBlueprint: "user",
				When: func(v any) (bool, error) {
					return v.(Task).Status == "assigned", nil
				},
			},
		},
		Insert: func(ctx context.Context, db seedling.DBTX, v Task) (Task, error) {
			v.ID = ids.Next()
			return v, nil
		},
	})
	useTestRegistry(t, reg)

	// Act & Assert: default Status is "open" → assignee skipped
	task1 := insertOne[Task](t, nil)
	if task1.AssigneeUserID != 0 {
		t.Fatalf("expected AssigneeUserID=0 for status=open, got %d", task1.AssigneeUserID)
	}

	// Act & Assert: Status "assigned" → assignee expanded
	task2 := insertOne[Task](t, nil, seedling.Set("Status", "assigned"))
	if task2.AssigneeUserID == 0 {
		t.Fatal("expected AssigneeUserID to be populated for status=assigned")
	}
}

func TestWhen_OptionOverridesBlueprintWhen(t *testing.T) {
	// Arrange: blueprint-level When always returns false
	ids := seedlingtest.NewIDSequence()
	reg := seedling.NewRegistry()
	seedling.MustRegisterTo(reg, seedling.Blueprint[Company]{
		Name: "company", Table: "companies", PKField: "ID",
		Defaults: func(*seedling.Scope) Company { return Company{Name: "test-company"} },
		Insert: func(ctx context.Context, db seedling.DBTX, v Company) (Company, error) {
			v.ID = ids.Next()
			return v, nil
		},
	})
	seedling.MustRegisterTo(reg, seedling.Blueprint[User]{
		Name: "user", Table: "users", PKField: "ID",
		Defaults: func(*seedling.Scope) User { return User{Name: "test-user"} },
		Relations: []seedling.Relation{
			{Name: "company", Kind: seedling.BelongsTo, LocalField: "CompanyID", RefBlueprint: "company"},
		},
		Insert: func(ctx context.Context, db seedling.DBTX, v User) (User, error) {
			v.ID = ids.Next()
			return v, nil
		},
	})
	seedling.MustRegisterTo(reg, seedling.Blueprint[Project]{
		Name: "project", Table: "projects", PKField: "ID",
		Defaults: func(*seedling.Scope) Project { return Project{Name: "test-project"} },
		Relations: []seedling.Relation{
			{Name: "company", Kind: seedling.BelongsTo, LocalField: "CompanyID", RefBlueprint: "company"},
		},
		Insert: func(ctx context.Context, db seedling.DBTX, v Project) (Project, error) {
			v.ID = ids.Next()
			return v, nil
		},
	})
	seedling.MustRegisterTo(reg, seedling.Blueprint[Task]{
		Name: "task", Table: "tasks", PKField: "ID",
		Defaults: func(*seedling.Scope) Task { return Task{Title: "test-task", Status: "open"} },
		Relations: []seedling.Relation{
			{Name: "project", Kind: seedling.BelongsTo, LocalField: "ProjectID", RefBlueprint: "project"},
			{
				Name: "assignee", Kind: seedling.BelongsTo, LocalField: "AssigneeUserID", RefBlueprint: "user",
				When: func(any) (bool, error) {
					return false, nil // blueprint says never expand
				},
			},
		},
		Insert: func(ctx context.Context, db seedling.DBTX, v Task) (Task, error) {
			v.ID = ids.Next()
			return v, nil
		},
	})
	useTestRegistry(t, reg)

	// Act: option-level When returns true → should override blueprint's When
	task := insertOne[Task](t, nil,
		seedling.When("assignee", func(t Task) bool {
			return true // always expand at insert time
		}),
	)

	// Assert: option-level When overrode blueprint-level When
	if task.AssigneeUserID == 0 {
		t.Fatal("expected option-level When to override blueprint-level When")
	}
}

func TestWhen_HasMany(t *testing.T) {
	// Arrange: department with conditional HasMany employees
	ids := seedlingtest.NewIDSequence()
	reg := seedling.NewRegistry()
	seedling.MustRegisterTo(reg, seedling.Blueprint[Department]{
		Name: "department", Table: "departments", PKField: "ID",
		Defaults: func(*seedling.Scope) Department { return Department{Name: "engineering"} },
		Relations: []seedling.Relation{
			{
				Name: "employees", Kind: seedling.HasMany, LocalField: "DepartmentID",
				RefBlueprint: "employee", Count: 2,
				When: func(v any) (bool, error) {
					return v.(Department).Name != "empty", nil
				},
			},
		},
		Insert: func(ctx context.Context, db seedling.DBTX, v Department) (Department, error) {
			v.ID = ids.Next()
			return v, nil
		},
	})
	seedling.MustRegisterTo(reg, seedling.Blueprint[Employee]{
		Name: "employee", Table: "employees", PKField: "ID",
		Defaults: func(*seedling.Scope) Employee { return Employee{Name: "employee"} },
		Relations: []seedling.Relation{
			{Name: "department", Kind: seedling.BelongsTo, LocalField: "DepartmentID", RefBlueprint: "department"},
		},
		Insert: func(ctx context.Context, db seedling.DBTX, v Employee) (Employee, error) {
			v.ID = ids.Next()
			return v, nil
		},
	})
	useTestRegistry(t, reg)

	// Act & Assert: "engineering" → employees created
	plan1 := build[Department](t)
	result1 := plan1.Insert(t, nil)
	employees1, _ := seedling.NodesAs[Employee](result1, "employee")
	if len(employees1) != 2 {
		t.Fatalf("expected 2 employees for engineering, got %d", len(employees1))
	}

	// Act & Assert: "empty" → employees skipped
	plan2 := build[Department](t, seedling.Set("Name", "empty"))
	result2 := plan2.Insert(t, nil)
	employees2, _ := seedling.NodesAs[Employee](result2, "employee")
	if len(employees2) != 0 {
		t.Fatalf("expected 0 employees for empty department, got %d", len(employees2))
	}
}

func TestWhenFunc_BlueprintLevel(t *testing.T) {
	// Arrange: use WhenFunc for type-safe blueprint-level When predicate
	ids := seedlingtest.NewIDSequence()
	reg := seedling.NewRegistry()
	seedling.MustRegisterTo(reg, seedling.Blueprint[Company]{
		Name: "company", Table: "companies", PKField: "ID",
		Defaults: func(*seedling.Scope) Company { return Company{Name: "test-company"} },
		Insert: func(ctx context.Context, db seedling.DBTX, v Company) (Company, error) {
			v.ID = ids.Next()
			return v, nil
		},
	})
	seedling.MustRegisterTo(reg, seedling.Blueprint[User]{
		Name: "user", Table: "users", PKField: "ID",
		Defaults: func(*seedling.Scope) User { return User{Name: "test-user"} },
		Relations: []seedling.Relation{
			{Name: "company", Kind: seedling.BelongsTo, LocalField: "CompanyID", RefBlueprint: "company"},
		},
		Insert: func(ctx context.Context, db seedling.DBTX, v User) (User, error) {
			v.ID = ids.Next()
			return v, nil
		},
	})
	seedling.MustRegisterTo(reg, seedling.Blueprint[Project]{
		Name: "project", Table: "projects", PKField: "ID",
		Defaults: func(*seedling.Scope) Project { return Project{Name: "test-project"} },
		Relations: []seedling.Relation{
			{Name: "company", Kind: seedling.BelongsTo, LocalField: "CompanyID", RefBlueprint: "company"},
		},
		Insert: func(ctx context.Context, db seedling.DBTX, v Project) (Project, error) {
			v.ID = ids.Next()
			return v, nil
		},
	})
	seedling.MustRegisterTo(reg, seedling.Blueprint[Task]{
		Name: "task", Table: "tasks", PKField: "ID",
		Defaults: func(*seedling.Scope) Task { return Task{Title: "test-task", Status: "open"} },
		Relations: []seedling.Relation{
			{Name: "project", Kind: seedling.BelongsTo, LocalField: "ProjectID", RefBlueprint: "project"},
			{
				Name: "assignee", Kind: seedling.BelongsTo, LocalField: "AssigneeUserID", RefBlueprint: "user",
				When: seedling.WhenFunc(func(t Task) bool {
					return t.Status == "assigned"
				}),
			},
		},
		Insert: func(ctx context.Context, db seedling.DBTX, v Task) (Task, error) {
			v.ID = ids.Next()
			return v, nil
		},
	})
	useTestRegistry(t, reg)

	// Act & Assert: default Status is "open" → assignee skipped
	task1 := insertOne[Task](t, nil)
	if task1.AssigneeUserID != 0 {
		t.Fatalf("expected AssigneeUserID=0 for status=open, got %d", task1.AssigneeUserID)
	}

	// Act & Assert: Status "assigned" → assignee expanded
	task2 := insertOne[Task](t, nil, seedling.Set("Status", "assigned"))
	if task2.AssigneeUserID == 0 {
		t.Fatal("expected AssigneeUserID to be populated for status=assigned")
	}
}

// ---------------------------------------------------------------------------
// P1 regression: AfterInsertE failure returns Result for cleanup
// ---------------------------------------------------------------------------

func TestInsertOneE_AfterInsertEFailure_ReturnsResult(t *testing.T) {
	// Arrange
	ids := seedlingtest.NewIDSequence()
	reg := seedlingtest.NewRegistry()

	var deleted []int
	seedling.MustRegisterTo(reg, seedling.Blueprint[Company]{
		Name:    "company",
		Table:   "companies",
		PKField: "ID",
		Defaults: func(*seedling.Scope) Company {
			return Company{Name: "cleanup-test"}
		},
		Insert: func(ctx context.Context, db seedling.DBTX, v Company) (Company, error) {
			v.ID = ids.Next()
			return v, nil
		},
		Delete: func(ctx context.Context, db seedling.DBTX, v Company) error {
			deleted = append(deleted, v.ID)
			return nil
		},
	})

	sess := seedling.NewSession[Company](reg)
	afterErr := fmt.Errorf("after-insert boom")

	// Act
	result, err := sess.InsertOneE(t.Context(), nil,
		seedling.AfterInsertE(func(c Company, db seedling.DBTX) error {
			return afterErr
		}),
	)

	// Assert
	if err == nil {
		t.Fatal("expected error from AfterInsertE callback")
	}
	if !errors.Is(err, afterErr) {
		t.Fatalf("got %v, want wrapped %v", err, afterErr)
	}
	if result.Root().ID == 0 {
		t.Fatal("expected result to have a valid root with non-zero ID")
	}

	// CleanupE should not panic and should invoke Delete
	cleanupErr := result.CleanupE(t.Context(), nil)
	if cleanupErr != nil {
		t.Fatalf("CleanupE returned unexpected error: %v", cleanupErr)
	}
	if len(deleted) == 0 {
		t.Fatal("expected CleanupE to call Delete at least once")
	}
}

func TestPlanInsertE_InsertFailureReturnsPartialResult(t *testing.T) {
	// Arrange
	reg := seedlingtest.NewRegistry()
	insertErr := errors.New("insert user")
	var deletedCompanies []int
	deletedUsers := 0

	seedling.MustRegisterTo(reg, seedling.Blueprint[Company]{
		Name:    "company",
		Table:   "companies",
		PKField: "ID",
		Defaults: func(*seedling.Scope) Company {
			return Company{Name: "inserted-before-failure"}
		},
		Insert: func(ctx context.Context, db seedling.DBTX, v Company) (Company, error) {
			v.ID = 41
			return v, nil
		},
		Delete: func(ctx context.Context, db seedling.DBTX, v Company) error {
			deletedCompanies = append(deletedCompanies, v.ID)
			return nil
		},
	})
	seedling.MustRegisterTo(reg, seedling.Blueprint[User]{
		Name:    "user",
		Table:   "users",
		PKField: "ID",
		Defaults: func(*seedling.Scope) User {
			return User{Name: "fails"}
		},
		Relations: []seedling.Relation{
			{
				Name:         "company",
				Kind:         seedling.BelongsTo,
				LocalField:   "CompanyID",
				RefBlueprint: "company",
			},
		},
		Insert: func(ctx context.Context, db seedling.DBTX, v User) (User, error) {
			return User{}, insertErr
		},
		Delete: func(ctx context.Context, db seedling.DBTX, v User) error {
			deletedUsers++
			return nil
		},
	})

	plan, err := seedling.NewSession[User](reg).BuildE()
	if err != nil {
		t.Fatal(err)
	}

	// Act
	result, err := plan.InsertE(t.Context(), nil)

	// Assert
	if !errors.Is(err, insertErr) {
		t.Fatalf("got %v, want wrapped %v", err, insertErr)
	}
	if result.Root().ID != 0 {
		t.Fatalf("got failed root ID %d, want 0", result.Root().ID)
	}
	companyNode, ok := result.Node("company")
	if !ok {
		t.Fatal("expected inserted company in partial result")
	}
	if got, want := companyNode.Value().(Company).ID, 41; got != want {
		t.Fatalf("got company ID %d, want %d", got, want)
	}
	if _, ok := result.Node("user"); ok {
		t.Fatal("did not expect failed user in partial result")
	}

	if err := result.CleanupE(t.Context(), nil); err != nil {
		t.Fatalf("cleanup partial result: %v", err)
	}
	if !reflect.DeepEqual(deletedCompanies, []int{41}) {
		t.Fatalf("got deleted company IDs %v, want [41]", deletedCompanies)
	}
	if deletedUsers != 0 {
		t.Fatalf("got %d user deletes, want 0", deletedUsers)
	}
}

func TestInsertManyE_AfterInsertEFailure_ReturnsBatchResult(t *testing.T) {
	// Arrange
	ids := seedlingtest.NewIDSequence()
	reg := seedlingtest.NewRegistry()
	var deleted []int

	seedling.MustRegisterTo(reg, seedling.Blueprint[Company]{
		Name:    "company",
		Table:   "companies",
		PKField: "ID",
		Defaults: func(*seedling.Scope) Company {
			return Company{Name: "many-test"}
		},
		Insert: func(ctx context.Context, db seedling.DBTX, v Company) (Company, error) {
			v.ID = ids.Next()
			return v, nil
		},
		Delete: func(ctx context.Context, db seedling.DBTX, v Company) error {
			deleted = append(deleted, v.ID)
			return nil
		},
	})

	sess := seedling.NewSession[Company](reg)
	callCount := 0
	afterErr := fmt.Errorf("after-insert fail on 2nd")

	// Act
	result, err := sess.InsertManyE(t.Context(), nil, 3,
		seedling.AfterInsertE(func(c Company, db seedling.DBTX) error {
			callCount++
			if callCount == 2 {
				return afterErr
			}
			return nil
		}),
	)

	// Assert
	if err == nil {
		t.Fatal("expected error from AfterInsertE callback on 2nd record")
	}
	if !errors.Is(err, afterErr) {
		t.Fatalf("got %v, want wrapped %v", err, afterErr)
	}
	if got, want := result.Len(), 3; got != want {
		t.Fatalf("got %v, want %v", got, want)
	}
	roots := result.Roots()
	if len(roots) != 3 {
		t.Fatalf("got %d roots, want 3", len(roots))
	}
	if roots[0].ID == 0 || roots[1].ID == 0 || roots[2].ID == 0 {
		t.Fatal("expected all inserted roots to have non-zero IDs")
	}
	if result.DebugString() == "" {
		t.Fatal("expected non-empty DebugString")
	}
	if err := result.CleanupE(t.Context(), nil); err != nil {
		t.Fatalf("CleanupE returned unexpected error: %v", err)
	}
	if len(deleted) != 3 {
		t.Fatalf("got %d deleted records, want 3", len(deleted))
	}
}

func TestInsertMany_InsertsRootsInIndexOrder(t *testing.T) {
	// Arrange
	reg := seedlingtest.NewRegistry()
	ids := seedlingtest.NewIDSequence()
	var inserted []string
	inserters := seedlingtest.DefaultBasicInserters(ids)
	inserters.Company = func(_ context.Context, _ seedling.DBTX, v Company) (Company, error) {
		inserted = append(inserted, v.Name)
		v.ID = ids.Next()
		return v, nil
	}
	seedlingtest.RegisterBasic(t, reg, inserters)
	useTestRegistry(t, reg)
	want := make([]string, 12)
	for i := range want {
		want[i] = fmt.Sprintf("company-%d", i)
	}

	// Act
	result := session[Company](t).InsertMany(t, nil, 12,
		seedling.Seq("Name", func(i int) string { return fmt.Sprintf("company-%d", i) }),
	)

	// Assert
	if !slices.Equal(inserted, want) {
		t.Fatalf("inserted %v, want index order %v", inserted, want)
	}
	for i, root := range result.Roots() {
		if root.ID != i+1 {
			t.Fatalf("root %d got ID %d, want IDs assigned in index order", i, root.ID)
		}
	}
}

func TestInsertManyE_InsertFailureKeepsRootIndices(t *testing.T) {
	// Arrange
	reg := seedlingtest.NewRegistry()
	insertErr := errors.New("insert root one company")
	userInsertCalls := 0
	companyInsertCalls := 0
	companyDeleteCalls := 0
	var deletedUsers []string

	seedling.MustRegisterTo(reg, seedling.Blueprint[Company]{
		Name:    "company",
		Table:   "companies",
		PKField: "ID",
		Defaults: func(*seedling.Scope) Company {
			return Company{Name: "fails-after-root-zero"}
		},
		Insert: func(ctx context.Context, db seedling.DBTX, v Company) (Company, error) {
			companyInsertCalls++
			return Company{}, insertErr
		},
		Delete: func(ctx context.Context, db seedling.DBTX, v Company) error {
			companyDeleteCalls++
			return nil
		},
	})
	seedling.MustRegisterTo(reg, seedling.Blueprint[User]{
		Name:    "user",
		Table:   "users",
		PKField: "ID",
		Defaults: func(*seedling.Scope) User {
			return User{Name: "unset"}
		},
		Relations: []seedling.Relation{
			{
				Name:         "company",
				Kind:         seedling.BelongsTo,
				LocalField:   "CompanyID",
				RefBlueprint: "company",
				Optional:     true,
				When: seedling.WhenFunc(func(v User) bool {
					return v.Name == "root-1"
				}),
			},
		},
		Insert: func(ctx context.Context, db seedling.DBTX, v User) (User, error) {
			userInsertCalls++
			v.ID = 42
			return v, nil
		},
		Delete: func(ctx context.Context, db seedling.DBTX, v User) error {
			deletedUsers = append(deletedUsers, v.Name)
			return nil
		},
	})

	// Act
	result, err := seedling.NewSession[User](reg).InsertManyE(t.Context(), nil, 3,
		seedling.Seq("Name", func(i int) string {
			return fmt.Sprintf("root-%d", i)
		}),
	)

	// Assert
	if !errors.Is(err, insertErr) {
		t.Fatalf("got %v, want wrapped %v", err, insertErr)
	}
	// Roots 0 and 2 have no parent and are inserted in the first wave; root 1
	// waits for its company, whose insert fails.
	if got, want := result.Len(), 2; got != want {
		t.Fatalf("got %d completed roots, want %d", got, want)
	}
	if roots := result.Roots(); len(roots) != 2 || roots[0].Name != "root-0" || roots[1].Name != "root-2" {
		t.Fatalf("got completed roots %v, want root-0 and root-2", roots)
	}
	for _, i := range []int{0, 2} {
		root, ok := result.RootAt(i)
		if want := fmt.Sprintf("root-%d", i); !ok || root.Name != want {
			t.Fatalf("got root at original index %d (%v, %t), want %s", i, root, ok, want)
		}
	}
	if _, ok := result.RootAt(1); ok {
		t.Fatal("did not expect a root at original index 1 after the failure")
	}
	if _, ok := result.NodeAt(1, "user"); ok {
		t.Fatal("did not expect nodes scoped to failed root index 1")
	}
	rootNode, ok := result.NodeAt(0, "user")
	if !ok || rootNode.Value().(User).Name != "root-0" {
		t.Fatal("expected user node scoped to successful root index 0")
	}
	if got, want := len(result.All()), 2; got != want {
		t.Fatalf("got %d completed nodes, want %d", got, want)
	}
	if userInsertCalls != 2 || companyInsertCalls != 1 {
		t.Fatalf("got user/company Insert calls %d/%d, want 2/1", userInsertCalls, companyInsertCalls)
	}

	if err := result.CleanupE(t.Context(), nil); err != nil {
		t.Fatalf("cleanup partial batch result: %v", err)
	}
	if !reflect.DeepEqual(deletedUsers, []string{"root-2", "root-0"}) {
		t.Fatalf("got deleted users %v, want [root-2 root-0]", deletedUsers)
	}
	if companyDeleteCalls != 0 {
		t.Fatalf("got %d company deletes, want 0", companyDeleteCalls)
	}
}

// ---------------------------------------------------------------------------
// P1 regression: When type mismatch returns error
// ---------------------------------------------------------------------------

func TestBuildE_WhenTypeMismatch_ReturnsError(t *testing.T) {
	// Arrange
	setupBlueprints(t)

	// Act
	// Task has an "assignee" relation to User, not Company.
	// When[Company] will fail because the root value is a Task, not a Company.
	_, err := buildE[Task](t,
		seedling.When[Company]("assignee", func(c Company) bool {
			return c.Name == "test"
		}),
	)

	// Assert
	if err == nil {
		t.Fatal("expected error for When type mismatch")
	}
	if !errors.Is(err, seedling.ErrTypeMismatch) {
		t.Fatalf("got %v, want %v", err, seedling.ErrTypeMismatch)
	}
	if !strings.Contains(err.Error(), "type mismatch") {
		t.Fatalf("expected error to contain %q, got %v", "type mismatch", err)
	}
}

func TestBuildE_WhenUnknownRelation_ReturnsError(t *testing.T) {
	// Arrange
	setupBlueprints(t)

	// Act
	_, err := buildE[Task](t,
		seedling.When[Task]("nonexistent", func(task Task) bool {
			return true
		}),
	)

	// Assert
	if err == nil {
		t.Fatal("expected error for When on unknown relation")
	}
	if !errors.Is(err, seedling.ErrRelationNotFound) {
		t.Fatalf("got %v, want %v", err, seedling.ErrRelationNotFound)
	}
}

// ---------------------------------------------------------------------------
// P1 regression: Nested BlueprintTrait resolution
// ---------------------------------------------------------------------------

func TestInsertOneE_NestedBlueprintTrait(t *testing.T) {
	// Arrange
	ids := seedlingtest.NewIDSequence()
	reg := seedlingtest.NewRegistry()

	seedling.MustRegisterTo(reg, seedling.Blueprint[Company]{
		Name:    "company",
		Table:   "companies",
		PKField: "ID",
		Defaults: func(*seedling.Scope) Company {
			return Company{Name: "default-company"}
		},
		Traits: map[string][]seedling.Option{
			"big": {seedling.Set("Name", "big-corp")},
		},
		Insert: func(ctx context.Context, db seedling.DBTX, v Company) (Company, error) {
			v.ID = ids.Next()
			return v, nil
		},
	})

	seedling.MustRegisterTo(reg, seedling.Blueprint[User]{
		Name:    "user",
		Table:   "users",
		PKField: "ID",
		Defaults: func(*seedling.Scope) User {
			return User{Name: "test-user"}
		},
		Relations: []seedling.Relation{
			{Name: "company", Kind: seedling.BelongsTo, LocalField: "CompanyID", RefBlueprint: "company"},
		},
		Insert: func(ctx context.Context, db seedling.DBTX, v User) (User, error) {
			v.ID = ids.Next()
			return v, nil
		},
	})

	sess := seedling.NewSession[User](reg)

	// Act
	result, err := sess.InsertOneE(t.Context(), nil,
		seedling.Ref("company", seedling.BlueprintTrait("big")),
	)
	// Assert
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	companyNode, ok := result.Node("company")
	if !ok {
		t.Fatal("expected to find a 'company' node in result")
	}
	company := companyNode.Value().(Company)
	if company.Name != "big-corp" {
		t.Fatalf("got company.Name = %q, want %q", company.Name, "big-corp")
	}
}

func TestBuildE_TraitOfTrait(t *testing.T) {
	// Arrange
	ids := seedlingtest.NewIDSequence()
	reg := seedlingtest.NewRegistry()

	seedling.MustRegisterTo(reg, seedling.Blueprint[Company]{
		Name:    "company",
		Table:   "companies",
		PKField: "ID",
		Defaults: func(*seedling.Scope) Company {
			return Company{Name: "default-company"}
		},
		Traits: map[string][]seedling.Option{
			"base":     {seedling.Set("Name", "base-company")},
			"extended": {seedling.BlueprintTrait("base")},
		},
		Insert: func(ctx context.Context, db seedling.DBTX, v Company) (Company, error) {
			v.ID = ids.Next()
			return v, nil
		},
	})

	sess := seedling.NewSession[Company](reg)

	// Act
	plan, err := sess.BuildE(seedling.BlueprintTrait("extended"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	result, err := plan.InsertE(t.Context(), nil)
	if err != nil {
		t.Fatalf("unexpected insert error: %v", err)
	}

	// Assert
	company := result.Root()
	if company.Name != "base-company" {
		t.Fatalf("got company.Name = %q, want %q (inherited from base trait)", company.Name, "base-company")
	}
}

// ---------------------------------------------------------------------------
// P1 regression: InsertOne returns Result
// ---------------------------------------------------------------------------

func TestInsertOne_ReturnsResult(t *testing.T) {
	// Arrange
	setupBlueprints(t)

	// Act
	result := session[Task](t).InsertOne(t, nil)

	// Assert
	task := result.Root()
	if task.ID == 0 {
		t.Fatal("expected task to have non-zero ID")
	}
	if task.Title != "test-task" {
		t.Fatalf("got task.Title = %q, want %q", task.Title, "test-task")
	}

	companyNode, ok := result.Node("company")
	if !ok {
		t.Fatal("expected to find a 'company' node in result")
	}
	company := companyNode.Value().(Company)
	if company.ID == 0 {
		t.Fatal("expected company node to have non-zero ID")
	}
}

func TestWithContext_AppliesInsideTraits(t *testing.T) {
	// Arrange
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	tests := []struct {
		name string
		opt  seedling.Option
	}{
		{name: "direct", opt: seedling.WithContext(canceled)},
		{name: "inline trait", opt: seedling.InlineTrait(seedling.WithContext(canceled))},
		{name: "blueprint trait", opt: seedling.BlueprintTrait("canceled")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reg := seedling.NewRegistry()
			inserted := 0
			seedling.MustRegisterTo(reg, seedling.Blueprint[Company]{
				Name:    "company",
				Table:   "companies",
				PKField: "ID",
				Traits: map[string][]seedling.Option{
					"canceled": {seedling.WithContext(canceled)},
				},
				Insert: func(_ context.Context, _ seedling.DBTX, v Company) (Company, error) {
					inserted++
					v.ID = inserted
					return v, nil
				},
			})
			useTestRegistry(t, reg)

			// Act
			_, oneErr := session[Company](t).InsertOneE(t.Context(), nil, tt.opt)
			_, manyErr := session[Company](t).InsertManyE(t.Context(), nil, 2, tt.opt)
			plan, err := session[Company](t).BuildE(tt.opt)
			if err != nil {
				t.Fatal(err)
			}
			_, planErr := plan.InsertE(t.Context(), nil)

			// Assert
			for name, err := range map[string]error{"InsertOneE": oneErr, "InsertManyE": manyErr, "Plan.InsertE": planErr} {
				if !errors.Is(err, context.Canceled) {
					t.Errorf("%s error = %v, want %v", name, err, context.Canceled)
				}
			}
			if inserted != 0 {
				t.Fatalf("inserted %d records, want 0", inserted)
			}
		})
	}
}

func TestWithContext_TraitContextValueReachesInsert(t *testing.T) {
	// Arrange
	var captured context.Context
	registerContextCompany(t, &captured)
	ctx := context.WithValue(t.Context(), ctxKey{}, "from-trait")

	// Act
	insertMany[Company](t, nil, 2, seedling.InlineTrait(seedling.WithContext(ctx)))

	// Assert
	if got, _ := captured.Value(ctxKey{}).(string); got != "from-trait" {
		t.Fatalf("context value = %q, want %q", got, "from-trait")
	}
}

func registerSequenceTraitBlueprints(tb testing.TB) {
	tb.Helper()
	reg := seedling.NewRegistry()
	ids := seedlingtest.NewIDSequence()
	existing := []Company{{ID: 100, Name: "existing-0"}, {ID: 101, Name: "existing-1"}}

	seedling.MustRegisterTo(reg, seedling.Blueprint[Company]{
		Name:    "company",
		Table:   "companies",
		PKField: "ID",
		Defaults: func(*seedling.Scope) Company {
			return Company{Name: "test-company"}
		},
		Traits: map[string][]seedling.Option{
			"numbered": {seedling.Seq("Name", func(i int) string { return fmt.Sprintf("company-%d", i) })},
		},
		Insert: func(_ context.Context, _ seedling.DBTX, v Company) (Company, error) {
			v.ID = ids.Next()
			return v, nil
		},
	})
	seedling.MustRegisterTo(reg, seedling.Blueprint[User]{
		Name:    "user",
		Table:   "users",
		PKField: "ID",
		Relations: []seedling.Relation{
			{Name: "company", Kind: seedling.BelongsTo, LocalField: "CompanyID", RefBlueprint: "company"},
		},
		Traits: map[string][]seedling.Option{
			"numbered": {seedling.Seq("Name", func(i int) string { return fmt.Sprintf("user-%d", i) })},
			"numbered_company": {seedling.SeqRef("company", func(int) []seedling.Option {
				return []seedling.Option{seedling.BlueprintTrait("numbered")}
			})},
			"existing_company": {seedling.SeqUse("company", func(i int) Company { return existing[i] })},
		},
		Insert: func(_ context.Context, _ seedling.DBTX, v User) (User, error) {
			v.ID = ids.Next()
			return v, nil
		},
	})
	useTestRegistry(tb, reg)
}

func TestInsertMany_ResolvesSequenceOptionsInBlueprintTraits(t *testing.T) {
	t.Run("seq", func(t *testing.T) {
		// Arrange
		registerSequenceTraitBlueprints(t)

		// Act
		users := insertMany[User](t, nil, 2, seedling.BlueprintTrait("numbered"))

		// Assert
		if users[0].Name != "user-0" || users[1].Name != "user-1" {
			t.Fatalf("got names %q and %q, want user-0 and user-1", users[0].Name, users[1].Name)
		}
	})

	t.Run("seq ref returning a trait", func(t *testing.T) {
		// Arrange
		registerSequenceTraitBlueprints(t)

		// Act
		result, err := insertManyE[User](t.Context(), t, nil, 2, seedling.BlueprintTrait("numbered_company"))
		if err != nil {
			t.Fatal(err)
		}

		// Assert
		for i := range 2 {
			company := result.MustNodeAt(i, "company").Value().(Company)
			if want := fmt.Sprintf("company-%d", i); company.Name != want {
				t.Fatalf("root %d company name = %q, want %q", i, company.Name, want)
			}
		}
	})

	t.Run("seq use", func(t *testing.T) {
		// Arrange
		registerSequenceTraitBlueprints(t)

		// Act
		users := insertMany[User](t, nil, 2, seedling.BlueprintTrait("existing_company"))

		// Assert
		if users[0].CompanyID != 100 || users[1].CompanyID != 101 {
			t.Fatalf("got company IDs %d and %d, want 100 and 101", users[0].CompanyID, users[1].CompanyID)
		}
	})

	t.Run("nested ref", func(t *testing.T) {
		// Arrange
		registerSequenceTraitBlueprints(t)

		// Act
		result, err := insertManyE[User](t.Context(), t, nil, 2, seedling.Ref("company", seedling.BlueprintTrait("numbered")))
		if err != nil {
			t.Fatal(err)
		}

		// Assert
		if got := len(result.Nodes("company")); got != 2 {
			t.Fatalf("got %d companies, want 2", got)
		}
	})

	t.Run("outside InsertMany", func(t *testing.T) {
		// Arrange
		registerSequenceTraitBlueprints(t)

		// Act
		_, err := buildE[User](t, seedling.BlueprintTrait("numbered"))

		// Assert
		if !errors.Is(err, seedling.ErrInvalidOption) {
			t.Fatalf("got %v, want %v", err, seedling.ErrInvalidOption)
		}
	})
}

type SetOrderEmbedded struct {
	Name string
}

type setOrderRecord struct {
	ID int
	SetOrderEmbedded
}

func TestSet_EmbeddedStructAndPromotedFieldApplyInOrder(t *testing.T) {
	// Arrange
	reg := seedling.NewRegistry()
	seedling.MustRegisterTo(reg, seedling.Blueprint[setOrderRecord]{
		Name:    "set_order_record",
		Table:   "set_order_records",
		PKField: "ID",
		Insert: func(_ context.Context, _ seedling.DBTX, v setOrderRecord) (setOrderRecord, error) {
			v.ID = 1
			return v, nil
		},
	})
	useTestRegistry(t, reg)
	whole := seedling.Set("SetOrderEmbedded", SetOrderEmbedded{Name: "embedded"})
	promoted := seedling.Set("Name", "explicit")

	// Act / Assert
	// Repeat to catch order that depends on map iteration.
	for range 50 {
		if got := insertOne[setOrderRecord](t, nil, whole, promoted).Name; got != "explicit" {
			t.Fatalf("struct then field: Name = %q, want %q", got, "explicit")
		}
		if got := insertOne[setOrderRecord](t, nil, promoted, whole).Name; got != "embedded" {
			t.Fatalf("field then struct: Name = %q, want %q", got, "embedded")
		}
	}
}

func TestBatchResult_NodesForRootIncludesHasManyChildrenOfSharedParent(t *testing.T) {
	// Arrange: project -> company (shared across roots) -> users (has-many).
	reg := seedling.NewRegistry()
	ids := seedlingtest.NewIDSequence()
	seedling.MustRegisterTo(reg, seedling.Blueprint[Company]{
		Name:    "company",
		Table:   "companies",
		PKField: "ID",
		Relations: []seedling.Relation{
			{Name: "users", Kind: seedling.HasMany, LocalField: "CompanyID", RefBlueprint: "user", Count: 1},
		},
		Insert: func(_ context.Context, _ seedling.DBTX, v Company) (Company, error) {
			v.ID = ids.Next()
			return v, nil
		},
	})
	seedling.MustRegisterTo(reg, seedling.Blueprint[User]{
		Name:    "user",
		Table:   "users",
		PKField: "ID",
		Relations: []seedling.Relation{
			{Name: "company", Kind: seedling.BelongsTo, LocalField: "CompanyID", RefBlueprint: "company"},
		},
		Insert: func(_ context.Context, _ seedling.DBTX, v User) (User, error) {
			v.ID = ids.Next()
			return v, nil
		},
	})
	seedling.MustRegisterTo(reg, seedling.Blueprint[Project]{
		Name:    "project",
		Table:   "projects",
		PKField: "ID",
		Relations: []seedling.Relation{
			{Name: "company", Kind: seedling.BelongsTo, LocalField: "CompanyID", RefBlueprint: "company"},
		},
		Insert: func(_ context.Context, _ seedling.DBTX, v Project) (Project, error) {
			v.ID = ids.Next()
			return v, nil
		},
	})
	useTestRegistry(t, reg)

	// Act: roots 0 and 1 share one company; root 2 gets a company of its own.
	result, err := insertManyE[Project](t.Context(), t, nil, 3,
		seedling.SeqRef("company", func(i int) []seedling.Option {
			name := "shared"
			if i == 2 {
				name = "own"
			}
			return []seedling.Option{seedling.Set("Name", name)}
		}),
	)
	if err != nil {
		t.Fatal(err)
	}

	// Assert
	if got := len(result.Nodes("user")); got != 2 {
		t.Fatalf("got %d users in the batch, want 2", got)
	}
	for i := range 3 {
		company := result.MustNodeAt(i, "company").Value().(Company)
		users, err := seedling.NodesAs[User](nodesForRoot{result: result, index: i}, "user")
		if err != nil {
			t.Fatal(err)
		}
		if len(users) != 1 || users[0].CompanyID != company.ID {
			t.Fatalf("root %d users = %+v, want one user of company %d", i, users, company.ID)
		}
		if got := len(result.NodesForRoot(i, "project")); got != 1 {
			t.Fatalf("root %d has %d projects, want 1", i, got)
		}
	}
}

// nodesForRoot adapts BatchResult.NodesForRoot to the lookup NodesAs accepts.
type nodesForRoot struct {
	result seedling.BatchResult[Project]
	index  int
}

func (n nodesForRoot) Nodes(name string) []seedling.NodeResult {
	return n.result.NodesForRoot(n.index, name)
}

func TestWithContext_NilOverridesCallerContext(t *testing.T) {
	// Arrange
	setupBlueprints(t)
	canceled, cancel := context.WithCancel(t.Context())
	cancel()

	// Act
	//nolint:staticcheck // a nil WithContext is the case under test
	result, err := session[Company](t).InsertOneE(canceled, nil, seedling.WithContext(nil))
	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if result.Root().ID == 0 {
		t.Fatal("expected non-zero ID")
	}
}
