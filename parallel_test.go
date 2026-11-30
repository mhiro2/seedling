package seedling_test

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/mhiro2/seedling"
	"github.com/mhiro2/seedling/seedlingtest"
)

// TestParallelTests_ShareRegistryAndCleanUpTheirOwnRows runs parallel tests
// against one registry, each with its own scope and AutoCleanup tracker, as a
// suite does under t.Parallel. Run it with -race.
func TestParallelTests_ShareRegistryAndCleanUpTheirOwnRows(t *testing.T) {
	// Arrange
	reg := seedlingtest.NewRegistry()
	ids := seedlingtest.NewIDSequence()
	var mu sync.Mutex
	live := map[string]bool{}
	var deletes atomic.Int64
	seedling.MustRegisterTo(reg, seedling.Blueprint[seedlingtest.Company]{
		Name: "company", Table: "companies", PKField: "ID",
		Defaults: func(s *seedling.Scope) seedlingtest.Company {
			return seedlingtest.Company{Name: s.Unique("company")}
		},
		InsertBatch: func(_ context.Context, _ seedling.DBTX, vs []seedlingtest.Company) ([]seedlingtest.Company, error) {
			mu.Lock()
			defer mu.Unlock()
			for i := range vs {
				if live[vs[i].Name] {
					return nil, fmt.Errorf("duplicate company name %q", vs[i].Name)
				}
				live[vs[i].Name] = true
				vs[i].ID = ids.Next()
			}
			return vs, nil
		},
		DeleteBatch: func(_ context.Context, _ seedling.DBTX, vs []seedlingtest.Company) error {
			deletes.Add(int64(len(vs)))
			return nil
		},
	})
	const tests, perTest = 16, 25

	// Act
	t.Run("group", func(t *testing.T) {
		for i := range tests {
			t.Run(fmt.Sprintf("test-%d", i), func(t *testing.T) {
				t.Parallel()
				seedling.AutoCleanup(t, nil)
				seedling.NewSession[seedlingtest.Company](reg).InsertMany(t, nil, perTest)
			})
		}
	})

	// Assert
	if got, want := len(live), tests*perTest; got != want {
		t.Fatalf("got %d distinct companies, want %d", got, want)
	}
	if got, want := deletes.Load(), int64(tests*perTest); got != want {
		t.Fatalf("got %d deletes, want %d", got, want)
	}
}
