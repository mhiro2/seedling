package seedling_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/mhiro2/seedling"
	"github.com/mhiro2/seedling/seedlingtest"
)

// batchDelete returns a DeleteBatch callback that records the call and fails
// while *fail is set.
func batchDelete[T any](calls *batchCalls, name string, fail *error) func(context.Context, seedling.DBTX, []T) error {
	return func(_ context.Context, _ seedling.DBTX, vs []T) error {
		calls.add(name, len(vs))
		if fail != nil && *fail != nil {
			return *fail
		}
		return nil
	}
}

// registerDeleteBatchBasic registers company, user, project, and task
// blueprints that insert one record at a time and delete through DeleteBatch
// only. A non-nil *failTask makes the task DeleteBatch fail.
func registerDeleteBatchBasic(t *testing.T, calls *batchCalls, failTask *error) *seedling.Registry {
	t.Helper()
	reg := seedlingtest.NewRegistry()
	ins := seedlingtest.DefaultBasicInserters(seedlingtest.NewIDSequence())
	seedling.MustRegisterTo(reg, seedling.Blueprint[seedlingtest.Company]{
		Name: "company", Table: "companies", PKField: "ID",
		Insert:      ins.Company,
		DeleteBatch: batchDelete[seedlingtest.Company](calls, "company", nil),
	})
	seedling.MustRegisterTo(reg, seedling.Blueprint[seedlingtest.User]{
		Name: "user", Table: "users", PKField: "ID",
		Relations: []seedling.Relation{
			{Name: "company", Kind: seedling.BelongsTo, LocalField: "CompanyID", RefBlueprint: "company"},
		},
		Insert:      ins.User,
		DeleteBatch: batchDelete[seedlingtest.User](calls, "user", nil),
	})
	seedling.MustRegisterTo(reg, seedling.Blueprint[seedlingtest.Project]{
		Name: "project", Table: "projects", PKField: "ID",
		Relations: []seedling.Relation{
			{Name: "company", Kind: seedling.BelongsTo, LocalField: "CompanyID", RefBlueprint: "company"},
		},
		Insert:      ins.Project,
		DeleteBatch: batchDelete[seedlingtest.Project](calls, "project", nil),
	})
	seedling.MustRegisterTo(reg, seedling.Blueprint[seedlingtest.Task]{
		Name: "task", Table: "tasks", PKField: "ID",
		Relations: []seedling.Relation{
			{Name: "project", Kind: seedling.BelongsTo, LocalField: "ProjectID", RefBlueprint: "project"},
			{Name: "assignee", Kind: seedling.BelongsTo, LocalField: "AssigneeUserID", RefBlueprint: "user"},
		},
		Insert:      ins.Task,
		DeleteBatch: batchDelete[seedlingtest.Task](calls, "task", failTask),
	})
	return reg
}

func TestDeleteBatch_DeletesOneCallPerBlueprintAndWaveChildrenFirst(t *testing.T) {
	// Arrange
	var calls batchCalls
	reg := registerDeleteBatchBasic(t, &calls, nil)
	result := seedling.NewSession[seedlingtest.Task](reg).InsertMany(t, nil, 3)

	// Act
	err := result.CleanupE(t.Context(), nil)
	// Assert
	if err != nil {
		t.Fatalf("CleanupE: %v", err)
	}
	if want := []string{"taskx3", "userx1", "projectx1", "companyx2"}; !slices.Equal(calls, want) {
		t.Fatalf("got DeleteBatch calls %v, want %v", calls, want)
	}
}

func TestDeleteBatch_PrefersDeleteForSingleRecord(t *testing.T) {
	// Arrange
	var calls batchCalls
	deletes := 0
	reg := seedlingtest.NewRegistry()
	ins := seedlingtest.DefaultBasicInserters(seedlingtest.NewIDSequence())
	seedling.MustRegisterTo(reg, seedling.Blueprint[seedlingtest.Company]{
		Name: "company", Table: "companies", PKField: "ID",
		Insert: ins.Company,
		Delete: func(context.Context, seedling.DBTX, seedlingtest.Company) error {
			deletes++
			return nil
		},
		DeleteBatch: batchDelete[seedlingtest.Company](&calls, "company", nil),
	})
	one := seedling.NewSession[seedlingtest.Company](reg).InsertOne(t, nil)
	many := seedling.NewSession[seedlingtest.Company](reg).InsertMany(t, nil, 2)

	// Act
	errOne := one.CleanupE(t.Context(), nil)
	errMany := many.CleanupE(t.Context(), nil)

	// Assert
	if errOne != nil || errMany != nil {
		t.Fatalf("CleanupE: %v, %v", errOne, errMany)
	}
	if deletes != 1 {
		t.Fatalf("got %d Delete calls, want 1", deletes)
	}
	if want := []string{"companyx2"}; !slices.Equal(calls, want) {
		t.Fatalf("got DeleteBatch calls %v, want %v", calls, want)
	}
}

func TestDeleteBatch_FailedCallIsRetriedWhole(t *testing.T) {
	// Arrange
	var calls batchCalls
	deleteErr := errors.New("lock timeout")
	failTask := deleteErr
	reg := registerDeleteBatchBasic(t, &calls, &failTask)
	tracker := seedling.AutoCleanup(t, nil)
	if _, err := seedling.NewSession[seedlingtest.Task](reg).WithCleanup(tracker).InsertManyE(t.Context(), nil, 2); err != nil {
		t.Fatalf("InsertManyE: %v", err)
	}

	// Act
	firstErr := tracker.CleanupE(t.Context())
	failTask = nil
	secondErr := tracker.CleanupE(t.Context())

	// Assert
	if !errors.Is(firstErr, deleteErr) || !errors.Is(firstErr, seedling.ErrDeleteFailed) {
		t.Fatalf("got first cleanup error %v, want the DeleteBatch error wrapped in ErrDeleteFailed", firstErr)
	}
	if secondErr != nil {
		t.Fatalf("second cleanup: %v", secondErr)
	}
	if want := []string{"taskx2", "taskx2", "userx1", "projectx1", "companyx2"}; !slices.Equal(calls, want) {
		t.Fatalf("got DeleteBatch calls %v, want %v", calls, want)
	}
	if tracker.Len() != 0 {
		t.Fatalf("got %d records left in the tracker, want 0", tracker.Len())
	}
}

func TestAutoCleanup_AcceptsDeleteBatchOnly(t *testing.T) {
	// Arrange
	var calls batchCalls
	reg := registerDeleteBatchBasic(t, &calls, nil)

	// Act
	t.Run("insert", func(t *testing.T) {
		seedling.AutoCleanup(t, nil)
		seedling.NewSession[seedlingtest.User](reg).InsertMany(t, nil, 2)
	})

	// Assert
	if want := []string{"userx2", "companyx1"}; !slices.Equal(calls, want) {
		t.Fatalf("got DeleteBatch calls %v, want %v", calls, want)
	}
}
