package seedling

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/mhiro2/seedling/internal/clone"
)

// Shared is a fixture inserted once and reused, read-only, by every test that
// asks for it: reference data such as a company or a plan catalog that many
// tests point at but none changes. The first [Shared.Get] inserts the record
// and its required parents through the handle the fixture was created with;
// every later Get returns the same record without touching the database. [Shared.Close] deletes the rows, typically from TestMain once
// every test has run:
//
//	var acme *seedling.Shared[Company]
//
//	func TestMain(m *testing.M) {
//	    acme = seedling.NewShared[Company](db, seedling.Set("Name", "acme"))
//	    code := m.Run()
//	    if err := acme.Close(context.Background()); err != nil {
//	        log.Print(err)
//	        code = 1
//	    }
//	    os.Exit(code)
//	}
//
//	func TestInvite(t *testing.T) {
//	    tx := seedling.WithTx(t, db)
//	    user := seedling.InsertOne[User](t, tx, seedling.Use("company", acme.Get(t))).Root()
//	    _ = user
//	}
//
// Create the fixture on an autocommitting handle, such as a *sql.DB or a
// pgxpool.Pool, so the rows are committed and tests on other connections and
// in their own transactions see them; seedling does not commit, so on a
// transaction handle the rows stay invisible to other connections until that
// transaction commits. Tests must not update or delete them, and the rows
// a test links to them must be gone, rolled back or cleaned up, before Close
// runs. Every blueprint the fixture inserts needs [Blueprint.Delete] or
// [Blueprint.DeleteBatch]; this is checked before anything is inserted.
//
// The fixture is planned in the scope the session or an [InScope] option
// picks, otherwise in the process-wide scope, so its values never collide
// with those of a test's own [TestScope]. An insert that fails is not
// retried: every later Get reports the same error, and Close still deletes
// what the failed insert wrote.
//
// A Shared is safe for concurrent use; concurrent first calls to Get insert
// the fixture once.
type Shared[T any] struct {
	session Session[T]
	db      DBTX
	opts    []Option
	tracker *CleanupTracker

	mu       sync.Mutex
	inserted bool
	closed   bool
	root     T
	err      error
}

// NewShared returns a fixture of type T, built from the package default
// registry with opts and inserted through db on its first Get.
func NewShared[T any](db DBTX, opts ...Option) *Shared[T] {
	return NewSession[T](nil).Shared(db, opts...)
}

// Shared returns a fixture of type T, built from the session's registry and
// scope with opts and inserted through db, or the session's database handle
// when db is nil, on its first Get.
func (s Session[T]) Shared(db DBTX, opts ...Option) *Shared[T] {
	db = s.resolveDB(db)
	tracker := &CleanupTracker{db: db}
	return &Shared[T]{
		session: s.WithCleanup(tracker),
		db:      db,
		opts:    cloneOptions(opts),
		tracker: tracker,
	}
}

// Get returns the fixture's record, inserting it on the first call. It fails
// the test on error. Each call returns a copy, so a test that changes the
// returned value, even through a pointer blueprint, changes no other test's.
func (f *Shared[T]) Get(tb testing.TB) T {
	tb.Helper()
	v, err := f.GetE(testContext(tb))
	if err != nil {
		tb.Fatalf("seedling: shared fixture: %v", err)
	}
	return v
}

// GetE is the error-returning form of [Shared.Get].
func (f *Shared[T]) GetE(ctx context.Context) (T, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	var zero T
	if f.closed {
		return zero, fmt.Errorf("%w: shared fixture is closed", ErrInvalidOption)
	}
	if !f.inserted {
		f.inserted = true
		result, err := f.session.InsertOneE(ctx, f.db, f.opts...)
		f.root, f.err = result.Root(), err
	}
	if f.err != nil {
		return zero, f.err
	}
	return clone.Value(f.root).(T), nil
}

// Close deletes the rows the fixture inserted, children first, and makes
// every later Get fail. Closing a fixture that was never inserted, or closing
// it again, deletes nothing. When a delete fails, the rows not yet deleted
// stay recorded and a later Close retries them.
func (f *Shared[T]) Close(ctx context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = true
	if err := f.tracker.CleanupE(ctx); err != nil {
		return fmt.Errorf("close shared fixture: %w", err)
	}
	return nil
}
