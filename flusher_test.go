package seedling_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/mhiro2/seedling"
	"github.com/mhiro2/seedling/seedlingtest"
)

// deferringDB queues every statement the callbacks issue until Flush, as a
// pipelining handle does.
type deferringDB struct {
	queued   []string
	sent     []string
	flushes  int
	flushErr error
}

func (d *deferringDB) queue(stmt string) { d.queued = append(d.queued, stmt) }

func (d *deferringDB) Flush(context.Context) error {
	d.flushes++
	if d.flushErr != nil {
		d.queued = nil
		return d.flushErr
	}
	d.sent = append(d.sent, d.queued...)
	d.queued = nil
	return nil
}

var _ seedling.Flusher = (*deferringDB)(nil)

// registerDeferred registers company and user blueprints whose keys come
// from Defaults and whose callbacks only queue statements on a deferringDB.
func registerDeferred(t *testing.T) *seedling.Registry {
	t.Helper()
	reg := seedlingtest.NewRegistry()
	seedling.MustRegisterTo(reg, seedling.Blueprint[seedlingtest.Company]{
		Name: "company", Table: "companies", PKField: "ID",
		Defaults: func(s *seedling.Scope) seedlingtest.Company { return seedlingtest.Company{ID: s.Seq("company")} },
		InsertBatch: func(_ context.Context, db seedling.DBTX, vs []seedlingtest.Company) ([]seedlingtest.Company, error) {
			for range vs {
				db.(*deferringDB).queue("insert company")
			}
			return vs, nil
		},
		DeleteBatch: func(_ context.Context, db seedling.DBTX, vs []seedlingtest.Company) error {
			for range vs {
				db.(*deferringDB).queue("delete company")
			}
			return nil
		},
	})
	seedling.MustRegisterTo(reg, seedling.Blueprint[seedlingtest.User]{
		Name: "user", Table: "users", PKField: "ID",
		Defaults: func(s *seedling.Scope) seedlingtest.User { return seedlingtest.User{ID: s.Seq("user")} },
		Relations: []seedling.Relation{
			{Name: "company", Kind: seedling.BelongsTo, LocalField: "CompanyID", RefBlueprint: "company"},
		},
		InsertBatch: func(_ context.Context, db seedling.DBTX, vs []seedlingtest.User) ([]seedlingtest.User, error) {
			for range vs {
				db.(*deferringDB).queue("insert user")
			}
			return vs, nil
		},
		DeleteBatch: func(_ context.Context, db seedling.DBTX, vs []seedlingtest.User) error {
			for range vs {
				db.(*deferringDB).queue("delete user")
			}
			return nil
		},
	})
	return reg
}

func TestFlusher_InsertFlushesOnceAfterTheLastCallback(t *testing.T) {
	// Arrange
	reg := registerDeferred(t)
	db := &deferringDB{}

	// Act
	result := seedling.NewSession[seedlingtest.User](reg).InsertMany(t, db, 2)

	// Assert
	if db.flushes != 1 {
		t.Fatalf("got %d flushes, want 1", db.flushes)
	}
	if want := []string{"insert company", "insert user", "insert user"}; !slices.Equal(db.sent, want) {
		t.Fatalf("got sent statements %v, want %v", db.sent, want)
	}
	company := seedling.MustNodeAs[seedlingtest.Company](result, "company")
	for _, user := range result.Roots() {
		if user.CompanyID != company.ID || company.ID == 0 {
			t.Fatalf("got user %+v, want the preset key %d of its company", user, company.ID)
		}
	}
}

func TestFlusher_FailedFlushFailsInsertAndKeepsNoRecord(t *testing.T) {
	// Arrange
	reg := registerDeferred(t)
	flushErr := errors.New("foreign key violation")
	db := &deferringDB{flushErr: flushErr}

	tracker := seedling.AutoCleanup(t, db)

	// Act
	result, err := seedling.NewSession[seedlingtest.User](reg).WithCleanup(tracker).InsertOneE(t.Context(), db)

	// Assert
	if !errors.Is(err, flushErr) || !errors.Is(err, seedling.ErrInsertFailed) {
		t.Fatalf("got %v, want the flush error wrapped in ErrInsertFailed", err)
	}
	// A deferred insert that failed may carry the key of an existing row, so
	// nothing is kept for cleanup to delete.
	if len(result.All()) != 0 || tracker.Len() != 0 {
		t.Fatalf("got %d result records and %d tracked, want none", len(result.All()), tracker.Len())
	}
}

func TestFlusher_FlushesAfterFailedCallback(t *testing.T) {
	// Arrange
	reg := registerDeferred(t)
	insertErr := errors.New("bad record")
	seedling.MustRegisterTo(reg, seedling.Blueprint[seedlingtest.Project]{
		Name: "project", Table: "projects", PKField: "ID",
		Relations: []seedling.Relation{
			{Name: "company", Kind: seedling.BelongsTo, LocalField: "CompanyID", RefBlueprint: "company"},
		},
		Insert: func(context.Context, seedling.DBTX, seedlingtest.Project) (seedlingtest.Project, error) {
			return seedlingtest.Project{}, insertErr
		},
	})
	db := &deferringDB{}

	// Act
	_, err := seedling.NewSession[seedlingtest.Project](reg).InsertOneE(t.Context(), db)

	// Assert
	if !errors.Is(err, insertErr) {
		t.Fatalf("got %v, want the insert error", err)
	}
	if want := []string{"insert company"}; db.flushes != 1 || !slices.Equal(db.sent, want) {
		t.Fatalf("got %d flushes sending %v, want the company insert flushed once", db.flushes, db.sent)
	}
}

func TestFlusher_CleanupFlushesOnceAndRetriesAfterFailedFlush(t *testing.T) {
	// Arrange
	reg := registerDeferred(t)
	db := &deferringDB{}
	tracker := seedling.AutoCleanup(t, db)
	seedling.NewSession[seedlingtest.User](reg).InsertMany(t, db, 2)
	db.sent, db.flushes = nil, 0
	db.flushErr = errors.New("connection reset")

	// Act
	firstErr := tracker.CleanupE(t.Context())
	db.flushErr = nil
	secondErr := tracker.CleanupE(t.Context())

	// Assert
	if !errors.Is(firstErr, seedling.ErrDeleteFailed) {
		t.Fatalf("got %v, want ErrDeleteFailed", firstErr)
	}
	if secondErr != nil {
		t.Fatalf("second cleanup: %v", secondErr)
	}
	if want := []string{"delete user", "delete user", "delete company"}; db.flushes != 2 || !slices.Equal(db.sent, want) {
		t.Fatalf("got %d flushes sending %v, want the retry to send %v", db.flushes, db.sent, want)
	}
	if tracker.Len() != 0 {
		t.Fatalf("got %d records left, want 0", tracker.Len())
	}
}

func TestFlusher_TrackerFlushesOnceForEveryInsert(t *testing.T) {
	// Arrange
	reg := registerDeferred(t)
	db := &deferringDB{}
	tracker := seedling.AutoCleanup(t, db)
	sess := seedling.NewSession[seedlingtest.User](reg)
	for range 3 {
		sess.InsertOne(t, db)
	}
	db.sent, db.flushes = nil, 0
	db.flushErr = errors.New("connection reset")

	// Act
	firstErr := tracker.CleanupE(t.Context())
	left := tracker.Len()
	db.flushErr = nil
	secondErr := tracker.CleanupE(t.Context())

	// Assert
	if !errors.Is(firstErr, seedling.ErrDeleteFailed) || secondErr != nil {
		t.Fatalf("got errors %v and %v, want ErrDeleteFailed and then success", firstErr, secondErr)
	}
	if left != 6 {
		t.Fatalf("got %d records left after the failed flush, want all 6", left)
	}
	want := slices.Repeat([]string{"delete user", "delete company"}, 3)
	if db.flushes != 2 || !slices.Equal(db.sent, want) {
		t.Fatalf("got %d flushes sending %v, want one per cleanup sending %v", db.flushes, db.sent, want)
	}
	if tracker.Len() != 0 {
		t.Fatalf("got %d records left, want 0", tracker.Len())
	}
}

func TestFlusher_TrackerKeepsOnlyTheFailedInsertWhenTheFlushSucceeds(t *testing.T) {
	// Arrange
	reg := registerDeferred(t)
	deleteErr := errors.New("locked")
	failing := true
	seedling.MustRegisterTo(reg, seedling.Blueprint[seedlingtest.Project]{
		Name: "project", Table: "projects", PKField: "ID",
		Insert: func(_ context.Context, _ seedling.DBTX, v seedlingtest.Project) (seedlingtest.Project, error) {
			return v, nil
		},
		Delete: func(_ context.Context, db seedling.DBTX, _ seedlingtest.Project) error {
			if failing {
				return deleteErr
			}
			db.(*deferringDB).queue("delete project")
			return nil
		},
	})
	db := &deferringDB{}
	tracker := seedling.AutoCleanup(t, db)
	seedling.NewSession[seedlingtest.User](reg).InsertOne(t, db)
	seedling.NewSession[seedlingtest.Project](reg).InsertOne(t, db)
	db.sent, db.flushes = nil, 0

	// Act
	err := tracker.CleanupE(t.Context())
	left := tracker.Len()
	failing = false
	retryErr := tracker.CleanupE(t.Context())

	// Assert
	if !errors.Is(err, deleteErr) || retryErr != nil {
		t.Fatalf("got errors %v and %v, want the delete error and then success", err, retryErr)
	}
	if left != 1 {
		t.Fatalf("got %d records left, want only the project", left)
	}
	if want := []string{"delete user", "delete company", "delete project"}; !slices.Equal(db.sent, want) {
		t.Fatalf("sent %v, want %v with nothing deleted twice", db.sent, want)
	}
}

func TestFlusher_UsesBatchCallbacksForSingleRecords(t *testing.T) {
	// Arrange: only the batch callbacks can defer their statements.
	reg := seedling.NewRegistry()
	seedling.MustRegisterTo(reg, seedling.Blueprint[seedlingtest.Company]{
		Name: "company", Table: "companies", PKField: "ID",
		Insert: func(_ context.Context, _ seedling.DBTX, v seedlingtest.Company) (seedlingtest.Company, error) {
			t.Error("Insert called on a deferring handle")
			return v, nil
		},
		InsertBatch: func(_ context.Context, db seedling.DBTX, vs []seedlingtest.Company) ([]seedlingtest.Company, error) {
			db.(*deferringDB).queue("insert company")
			return vs, nil
		},
		Delete: func(context.Context, seedling.DBTX, seedlingtest.Company) error {
			t.Error("Delete called on a deferring handle")
			return nil
		},
		DeleteBatch: func(_ context.Context, db seedling.DBTX, _ []seedlingtest.Company) error {
			db.(*deferringDB).queue("delete company")
			return nil
		},
	})
	db := &deferringDB{}

	// Act
	result := seedling.NewSession[seedlingtest.Company](reg).InsertOne(t, db)
	result.Cleanup(t, db)

	// Assert
	if want := []string{"insert company", "delete company"}; !slices.Equal(db.sent, want) {
		t.Fatalf("got sent statements %v, want %v", db.sent, want)
	}
}
