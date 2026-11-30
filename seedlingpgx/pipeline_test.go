package seedlingpgx_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/mhiro2/seedling"
	"github.com/mhiro2/seedling/seedlingpgx"
)

// stubHandle is a seedlingpgx.Handle that records batches through stubSender
// and every direct statement.
type stubHandle struct {
	stubSender
	direct []string
}

func (h *stubHandle) Exec(_ context.Context, sql string, _ ...any) (pgconn.CommandTag, error) {
	h.direct = append(h.direct, sql)
	return pgconn.NewCommandTag("SELECT 1"), nil
}

func (h *stubHandle) Query(_ context.Context, sql string, _ ...any) (pgx.Rows, error) {
	h.direct = append(h.direct, sql)
	return nil, errStubPgxUnsupported
}

func (h *stubHandle) QueryRow(_ context.Context, sql string, _ ...any) pgx.Row {
	h.direct = append(h.direct, sql)
	return stubRow{id: 1}
}

func (h *stubHandle) CopyFrom(_ context.Context, table pgx.Identifier, _ []string, _ pgx.CopyFromSource) (int64, error) {
	h.direct = append(h.direct, "COPY "+table.Sanitize())
	return 0, nil
}

var _ seedling.Flusher = (*seedlingpgx.Pipeline)(nil)

func queuedSQL(b *pgx.Batch) []string {
	out := make([]string, len(b.QueuedQueries))
	for i, q := range b.QueuedQueries {
		out[i] = q.SQL
	}
	return out
}

func TestPipeline_FlushSendsQueuedStatementsInOneBatch(t *testing.T) {
	// Arrange
	h := &stubHandle{}
	p := seedlingpgx.NewPipeline(h)
	p.Queue("INSERT a", 1)
	p.Queue("INSERT b", 2)

	// Act
	err := p.Flush(t.Context())
	errEmpty := p.Flush(t.Context())

	// Assert
	if err != nil || errEmpty != nil {
		t.Fatalf("Flush: %v, %v", err, errEmpty)
	}
	if len(h.batches) != 1 {
		t.Fatalf("got %d batches, want one, and none for an empty queue", len(h.batches))
	}
	if want := []string{"INSERT a", "INSERT b"}; !reflect.DeepEqual(queuedSQL(h.batches[0]), want) {
		t.Fatalf("got %v, want %v", queuedSQL(h.batches[0]), want)
	}
	if p.Len() != 0 {
		t.Fatalf("got %d statements still queued, want 0", p.Len())
	}
}

func TestPipeline_FlushReportsFailureAndEmptiesQueue(t *testing.T) {
	// Arrange
	closeErr := errors.New("foreign key violation")
	h := &stubHandle{stubSender: stubSender{closeErr: closeErr}}
	p := seedlingpgx.NewPipeline(h)
	p.Queue("INSERT a")

	// Act
	err := p.Flush(t.Context())

	// Assert
	if !errors.Is(err, closeErr) {
		t.Fatalf("got %v, want the batch error", err)
	}
	if p.Len() != 0 {
		t.Fatalf("got %d statements still queued, want 0", p.Len())
	}
}

func TestPipeline_DirectStatementsFlushFirst(t *testing.T) {
	// Arrange
	h := &stubHandle{}
	p := seedlingpgx.NewPipeline(h)

	// Act
	p.Queue("INSERT a")
	_, execErr := p.Exec(t.Context(), "UPDATE b")
	p.Queue("INSERT c")
	rowErr := p.QueryRow(t.Context(), "SELECT d").Scan(new(int))
	p.Queue("INSERT e")
	_, copyErr := p.CopyFrom(t.Context(), pgx.Identifier{"f"}, nil, nil)

	// Assert
	if execErr != nil || rowErr != nil || copyErr != nil {
		t.Fatalf("got %v, %v, %v", execErr, rowErr, copyErr)
	}
	if len(h.batches) != 3 {
		t.Fatalf("got %d batches, want each direct statement to flush first", len(h.batches))
	}
	if want := []string{"UPDATE b", "SELECT d", `COPY "f"`}; !reflect.DeepEqual(h.direct, want) {
		t.Fatalf("got direct statements %v, want %v", h.direct, want)
	}
}

func TestPipeline_SendBatchCarriesQueuedStatements(t *testing.T) {
	// Arrange
	h := &stubHandle{stubSender: stubSender{rowIDs: []int{0, 42}}}
	p := seedlingpgx.NewPipeline(h)
	p.Queue("INSERT queued")
	b := &pgx.Batch{}
	b.Queue("INSERT own RETURNING id")

	// Act
	results := p.SendBatch(t.Context(), b)
	var id int
	scanErr := results.QueryRow().Scan(&id)
	closeErr := results.Close()

	// Assert
	if scanErr != nil || closeErr != nil {
		t.Fatalf("got %v, %v", scanErr, closeErr)
	}
	if len(h.batches) != 1 {
		t.Fatalf("got %d batches, want one round trip", len(h.batches))
	}
	if want := []string{"INSERT queued", "INSERT own RETURNING id"}; !reflect.DeepEqual(queuedSQL(h.batches[0]), want) {
		t.Fatalf("got %v, want %v", queuedSQL(h.batches[0]), want)
	}
	if id != 42 {
		t.Fatalf("got id %d, want the row of the caller's own statement", id)
	}
}

func TestPipeline_SendBatchReportsQueuedFailureOnFirstRead(t *testing.T) {
	// Arrange
	queuedErr := errors.New("unique violation")
	h := &stubHandle{stubSender: stubSender{rowIDs: []int{0, 42}, execErrs: []error{queuedErr}}}
	p := seedlingpgx.NewPipeline(h)
	p.Queue("INSERT queued")
	b := &pgx.Batch{}
	b.Queue("INSERT own RETURNING id")

	// Act
	err := p.SendBatch(t.Context(), b).QueryRow().Scan(new(int))

	// Assert
	if !errors.Is(err, queuedErr) {
		t.Fatalf("got %v, want the queued statement's error", err)
	}
}

func TestBatchHelpers_QueueOnPipeline(t *testing.T) {
	// Arrange
	h := &stubHandle{stubSender: stubSender{rowIDs: []int{0, 0, 0, 9}}}
	p := seedlingpgx.NewPipeline(h)
	insertPreset := seedlingpgx.InsertBatch[user](`INSERT INTO users (id, name) VALUES ($1, $2)`,
		func(v user) []any { return []any{v.ID, v.Name} }, nil)
	del := seedlingpgx.DeleteBatch(`DELETE FROM users WHERE id = $1`, func(v user) []any { return []any{v.ID} })
	insertReturning := seedlingpgx.InsertBatch(`INSERT INTO users (company_id, name) VALUES ($1, $2) RETURNING id`, userArgs, scanUserID)

	// Act
	preset, insertErr := insertPreset(t.Context(), p, []user{{ID: 1, Name: "a"}, {ID: 2, Name: "b"}})
	deleteErr := del(t.Context(), p, []user{{ID: 3}})
	queuedBefore := p.Len()
	returned, returnErr := insertReturning(t.Context(), p, []user{{Name: "c"}})

	// Assert
	if insertErr != nil || deleteErr != nil || returnErr != nil {
		t.Fatalf("got %v, %v, %v", insertErr, deleteErr, returnErr)
	}
	if queuedBefore != 3 {
		t.Fatalf("got %d queued statements, want the preset inserts and the delete queued", queuedBefore)
	}
	if !reflect.DeepEqual(preset, []user{{ID: 1, Name: "a"}, {ID: 2, Name: "b"}}) {
		t.Fatalf("got %+v, want the records as given", preset)
	}
	if len(h.batches) != 1 || len(h.batches[0].QueuedQueries) != 4 {
		t.Fatalf("got %d batches, want the RETURNING insert to carry the queue in one round trip", len(h.batches))
	}
	if returned[0].ID != 9 {
		t.Fatalf("got %+v, want the ID scanned from the insert's own row", returned[0])
	}
}

func TestPipeline_NextFlushReportsFailedEarlySend(t *testing.T) {
	// Arrange
	sendErr := errors.New("foreign key violation")
	h := &stubHandle{stubSender: stubSender{closeErr: sendErr}}
	p := seedlingpgx.NewPipeline(h)
	p.Queue("INSERT a")

	// Act
	_, execErr := p.Exec(t.Context(), "UPDATE b")
	flushErr := p.Flush(t.Context())
	h.closeErr = nil
	nextErr := p.Flush(t.Context())

	// Assert
	if !errors.Is(execErr, sendErr) || !errors.Is(flushErr, sendErr) {
		t.Fatalf("got %v and %v, want the early send's failure from Exec and the next Flush", execErr, flushErr)
	}
	if nextErr != nil {
		t.Fatalf("got %v, want the failure reported once", nextErr)
	}
}

func TestPipeline_NextFlushReportsQueuedFailureCarriedBySendBatch(t *testing.T) {
	// Arrange
	queuedErr := errors.New("unique violation")
	h := &stubHandle{stubSender: stubSender{rowIDs: []int{0, 42}, execErrs: []error{queuedErr}}}
	p := seedlingpgx.NewPipeline(h)
	p.Queue("INSERT queued")
	b := &pgx.Batch{}
	b.Queue("INSERT own RETURNING id")

	// Act
	results := p.SendBatch(t.Context(), b)
	_ = results.QueryRow().Scan(new(int))
	_ = results.Close()
	flushErr := p.Flush(t.Context())

	// Assert
	if !errors.Is(flushErr, queuedErr) {
		t.Fatalf("got %v, want the queued statement's failure", flushErr)
	}
}

func TestPipeline_CleanupRetriesDeletesWhoseEarlySendFailed(t *testing.T) {
	// Arrange
	sendErr := errors.New("connection reset")
	h := &stubHandle{}
	p := seedlingpgx.NewPipeline(h)
	reg := seedling.NewRegistry()
	seedling.MustRegisterTo(reg, seedling.Blueprint[company]{
		Name: "company", PKField: "ID",
		Defaults: func(s *seedling.Scope) company { return company{ID: s.Seq("company")} },
		Insert:   func(_ context.Context, _ seedling.DBTX, v company) (company, error) { return v, nil },
		Delete: func(ctx context.Context, db seedling.DBTX, v company) error {
			_, err := db.(*seedlingpgx.Pipeline).Exec(ctx, "DELETE FROM companies WHERE id = $1", v.ID)
			return err //nolint:wrapcheck // the pipeline's error, checked by the test
		},
	})
	seedling.MustRegisterTo(reg, seedling.Blueprint[user]{
		Name: "user", PKField: "ID",
		Defaults:  func(s *seedling.Scope) user { return user{ID: s.Seq("user")} },
		Relations: []seedling.Relation{{Name: "company", Kind: seedling.BelongsTo, LocalField: "CompanyID", RefBlueprint: "company"}},
		Insert:    func(_ context.Context, _ seedling.DBTX, v user) (user, error) { return v, nil },
		DeleteBatch: seedlingpgx.DeleteBatch(`DELETE FROM users WHERE id = $1`,
			func(v user) []any { return []any{v.ID} }),
	})
	tracker := seedling.AutoCleanup(t, p)
	seedling.NewSession[user](reg).InsertOne(t, p)
	h.closeErr = sendErr

	// Act
	firstErr := tracker.CleanupE(t.Context())
	h.closeErr = nil
	h.batches = nil
	secondErr := tracker.CleanupE(t.Context())

	// Assert
	if !errors.Is(firstErr, sendErr) {
		t.Fatalf("got %v, want the failed early send", firstErr)
	}
	if secondErr != nil {
		t.Fatalf("second cleanup: %v", secondErr)
	}
	if len(h.batches) != 1 || !reflect.DeepEqual(queuedSQL(h.batches[0]), []string{"DELETE FROM users WHERE id = $1"}) {
		t.Fatalf("got batches %d, want the retry to send the user delete again", len(h.batches))
	}
}

func TestPipeline_NextFlushReportsFailureOfOwnStatementInCarryingBatch(t *testing.T) {
	// Arrange
	ownErr := errors.New("foreign key violation")
	h := &stubHandle{stubSender: stubSender{rowIDs: []int{0, 42}, execErrs: []error{nil, ownErr}}}
	p := seedlingpgx.NewPipeline(h)
	p.Queue("DELETE queued child")
	b := &pgx.Batch{}
	b.Queue("DELETE own parent")

	// Act
	results := p.SendBatch(t.Context(), b)
	_, execErr := results.Exec()
	_ = results.Close()
	flushErr := p.Flush(t.Context())

	// Assert
	if !errors.Is(execErr, ownErr) {
		t.Fatalf("got %v, want the caller's statement error", execErr)
	}
	// The batch rolled back as a whole, so the queued delete did not happen.
	if !errors.Is(flushErr, ownErr) {
		t.Fatalf("got %v, want the next Flush to report the rolled-back batch", flushErr)
	}
}

func TestPipeline_NextFlushReportsFailureSeenThroughQueryRows(t *testing.T) {
	// Arrange
	rowsErr := errors.New("canceling statement due to statement timeout")
	h := &stubHandle{stubSender: stubSender{rowsErr: rowsErr}}
	p := seedlingpgx.NewPipeline(h)
	p.Queue("DELETE queued child")
	b := &pgx.Batch{}
	b.Queue("SELECT own rows")

	// Act
	results := p.SendBatch(t.Context(), b)
	rows, queryErr := results.Query()
	for rows.Next() {
	}
	rows.Close()
	_ = results.Close()
	flushErr := p.Flush(t.Context())

	// Assert
	if queryErr != nil {
		t.Fatalf("Query: %v", queryErr)
	}
	if !errors.Is(flushErr, rowsErr) {
		t.Fatalf("got %v, want the rows' failure from the next Flush", flushErr)
	}
}

func TestPipeline_ReportsACarryingBatchFailureOnce(t *testing.T) {
	// Arrange
	closeErr := errors.New("foreign key violation")
	h := &stubHandle{stubSender: stubSender{closeErr: closeErr}}
	p := seedlingpgx.NewPipeline(h)
	p.Queue("DELETE queued child")
	b := &pgx.Batch{}
	b.Queue("DELETE own parent")
	results := p.SendBatch(t.Context(), b)

	// Act
	_ = results.Close()
	firstFlush := p.Flush(t.Context())
	_ = results.Close() // pgx returns the same error again
	secondFlush := p.Flush(t.Context())

	// Assert
	if !errors.Is(firstFlush, closeErr) {
		t.Fatalf("got %v, want the batch failure", firstFlush)
	}
	if secondFlush != nil {
		t.Fatalf("got %v, want the failure reported once", secondFlush)
	}
}
