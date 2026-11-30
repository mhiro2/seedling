package seedling_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/mhiro2/seedling"
	"github.com/mhiro2/seedling/seedlingtest"
)

// sharedLog records inserts and deletes by blueprint name.
type sharedLog struct {
	mu      sync.Mutex
	inserts []string
	deletes []string
}

func (l *sharedLog) insert(name string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.inserts = append(l.inserts, name)
}

func (l *sharedLog) delete(name string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.deletes = append(l.deletes, name)
}

// registerShared registers company and user blueprints that log their inserts
// and deletes. A non-nil userErr makes the user insert fail.
func registerShared(t *testing.T, log *sharedLog, userErr error) *seedling.Registry {
	t.Helper()
	reg := seedlingtest.NewRegistry()
	ids := seedlingtest.NewIDSequence()
	seedling.MustRegisterTo(reg, seedling.Blueprint[seedlingtest.Company]{
		Name: "company", Table: "companies", PKField: "ID",
		Insert: func(_ context.Context, _ seedling.DBTX, v seedlingtest.Company) (seedlingtest.Company, error) {
			log.insert("company")
			v.ID = ids.Next()
			return v, nil
		},
		Delete: func(context.Context, seedling.DBTX, seedlingtest.Company) error {
			log.delete("company")
			return nil
		},
	})
	seedling.MustRegisterTo(reg, seedling.Blueprint[*seedlingtest.User]{
		Name: "user", Table: "users", PKField: "ID",
		Relations: []seedling.Relation{
			{Name: "company", Kind: seedling.BelongsTo, LocalField: "CompanyID", RefBlueprint: "company"},
		},
		Insert: func(_ context.Context, _ seedling.DBTX, v *seedlingtest.User) (*seedlingtest.User, error) {
			if userErr != nil {
				return nil, userErr
			}
			log.insert("user")
			v.ID = ids.Next()
			return v, nil
		},
		Delete: func(context.Context, seedling.DBTX, *seedlingtest.User) error {
			log.delete("user")
			return nil
		},
	})
	return reg
}

func TestShared_InsertsOnceAndReturnsCopies(t *testing.T) {
	// Arrange
	var log sharedLog
	reg := registerShared(t, &log, nil)
	shared := seedling.NewSession[*seedlingtest.User](reg).Shared(nil, seedling.Set("Name", "alice"))

	// Act
	var first, second *seedlingtest.User
	t.Run("first", func(t *testing.T) {
		first = shared.Get(t)
		first.Name = "changed by the first test"
	})
	t.Run("second", func(t *testing.T) { second = shared.Get(t) })

	// Assert
	if want := []string{"company", "user"}; !slices.Equal(log.inserts, want) {
		t.Fatalf("got inserts %v, want %v once", log.inserts, want)
	}
	if second.Name != "alice" || second.ID != first.ID || second == first {
		t.Fatalf("got %+v, want an unchanged copy of the shared user", second)
	}
}

func TestShared_ConcurrentGetsInsertOnce(t *testing.T) {
	// Arrange
	var log sharedLog
	reg := registerShared(t, &log, nil)
	shared := seedling.NewSession[*seedlingtest.User](reg).Shared(nil)

	// Act
	var wg sync.WaitGroup
	ids := make([]int, 8)
	for i := range ids {
		wg.Go(func() {
			user, err := shared.GetE(t.Context())
			if err != nil {
				t.Errorf("GetE: %v", err)
				return
			}
			ids[i] = user.ID
		})
	}
	wg.Wait()

	// Assert
	if len(log.inserts) != 2 {
		t.Fatalf("got inserts %v, want the company and user once", log.inserts)
	}
	for _, id := range ids {
		if id != ids[0] {
			t.Fatalf("got user IDs %v, want one shared user", ids)
		}
	}
}

func TestShared_CloseDeletesChildrenFirstAndRejectsLaterGets(t *testing.T) {
	// Arrange
	var log sharedLog
	reg := registerShared(t, &log, nil)
	shared := seedling.NewSession[*seedlingtest.User](reg).Shared(nil)
	shared.Get(t)

	// Act
	err := shared.Close(t.Context())
	errAgain := shared.Close(t.Context())
	_, getErr := shared.GetE(t.Context())

	// Assert
	if err != nil || errAgain != nil {
		t.Fatalf("Close: %v, %v", err, errAgain)
	}
	if want := []string{"user", "company"}; !slices.Equal(log.deletes, want) {
		t.Fatalf("got deletes %v, want %v once", log.deletes, want)
	}
	if !errors.Is(getErr, seedling.ErrInvalidOption) {
		t.Fatalf("got %v, want ErrInvalidOption after Close", getErr)
	}
}

func TestShared_OutlivesTheTestsAutoCleanup(t *testing.T) {
	// Arrange
	var log sharedLog
	reg := registerShared(t, &log, nil)
	shared := seedling.NewSession[*seedlingtest.User](reg).Shared(nil)

	// Act
	t.Run("test", func(t *testing.T) {
		seedling.AutoCleanup(t, nil)
		shared.Get(t)
	})

	// Assert
	if len(log.deletes) != 0 {
		t.Fatalf("got deletes %v, want the shared rows kept after the test", log.deletes)
	}
}

func TestShared_FailedInsertIsReportedAgainAndCleanedUp(t *testing.T) {
	// Arrange
	var log sharedLog
	insertErr := errors.New("user insert failed")
	reg := registerShared(t, &log, insertErr)
	shared := seedling.NewSession[*seedlingtest.User](reg).Shared(nil)

	// Act
	_, firstErr := shared.GetE(t.Context())
	_, secondErr := shared.GetE(t.Context())
	closeErr := shared.Close(t.Context())

	// Assert
	if !errors.Is(firstErr, insertErr) || !errors.Is(secondErr, insertErr) {
		t.Fatalf("got %v and %v, want the insert error both times", firstErr, secondErr)
	}
	if want := []string{"company"}; !slices.Equal(log.inserts, want) {
		t.Fatalf("got inserts %v, want one attempt", log.inserts)
	}
	if closeErr != nil {
		t.Fatalf("Close: %v", closeErr)
	}
	if want := []string{"company"}; !slices.Equal(log.deletes, want) {
		t.Fatalf("got deletes %v, want the partial insert cleaned up", log.deletes)
	}
}

func TestShared_RequiresDeleteBeforeInserting(t *testing.T) {
	// Arrange
	reg := seedlingtest.NewRegistry()
	inserts := 0
	seedling.MustRegisterTo(reg, seedling.Blueprint[seedlingtest.Company]{
		Name: "company", Table: "companies", PKField: "ID",
		Insert: func(_ context.Context, _ seedling.DBTX, v seedlingtest.Company) (seedlingtest.Company, error) {
			inserts++
			return v, nil
		},
	})
	shared := seedling.NewSession[seedlingtest.Company](reg).Shared(nil)

	// Act
	_, err := shared.GetE(t.Context())

	// Assert
	if !errors.Is(err, seedling.ErrDeleteNotDefined) || inserts != 0 {
		t.Fatalf("got %v after %d inserts, want ErrDeleteNotDefined before any insert", err, inserts)
	}
}
