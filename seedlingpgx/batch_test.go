package seedlingpgx_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/mhiro2/seedling/seedlingpgx"
)

type user struct {
	ID        int
	CompanyID int
	Name      string
}

// stubSender records the batches it is sent and answers each queued
// statement in order from rows or execErrs.
type stubSender struct {
	batches  []*pgx.Batch
	rowIDs   []int   // ID scanned for each QueryRow, in order
	execErrs []error // error for each statement, in order; nil entries succeed
	closeErr error
	closed   int
	rowsErr  error // error the rows of a Query report from Err
}

func (s *stubSender) SendBatch(_ context.Context, b *pgx.Batch) pgx.BatchResults {
	s.batches = append(s.batches, b)
	return &stubResults{sender: s}
}

type stubResults struct {
	sender *stubSender
	next   int
}

func (r *stubResults) stmtErr() error {
	i := r.next
	r.next++
	if i < len(r.sender.execErrs) {
		return r.sender.execErrs[i]
	}
	return nil
}

func (r *stubResults) Exec() (pgconn.CommandTag, error) {
	return pgconn.NewCommandTag("INSERT 0 1"), r.stmtErr()
}

func (r *stubResults) Query() (pgx.Rows, error) {
	if err := r.stmtErr(); err != nil {
		return nil, err
	}
	return stubRows{err: r.sender.rowsErr}, nil
}

// stubRows is an empty result set whose Err reports err.
type stubRows struct {
	pgx.Rows
	err error
}

func (stubRows) Next() bool   { return false }
func (stubRows) Close()       {}
func (r stubRows) Err() error { return r.err }

func (r *stubResults) QueryRow() pgx.Row {
	i := r.next
	return stubRow{id: r.sender.rowIDs[i], err: r.stmtErr()}
}

func (*stubResults) Tx() pgx.Tx { return nil }

func (r *stubResults) Close() error {
	r.sender.closed++
	return r.sender.closeErr
}

type stubRow struct {
	id  int
	err error
}

func (r stubRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	*dest[0].(*int) = r.id
	return nil
}

func userArgs(v user) []any { return []any{v.CompanyID, v.Name} }

func scanUserID(row pgx.Row, v user) (user, error) {
	if err := row.Scan(&v.ID); err != nil {
		return v, fmt.Errorf("scan user id: %w", err)
	}
	return v, nil
}

func queuedArgs(b *pgx.Batch) [][]any {
	out := make([][]any, len(b.QueuedQueries))
	for i, q := range b.QueuedQueries {
		out[i] = q.Arguments
	}
	return out
}

func TestInsertBatch_PipelinesOneStatementPerRecord(t *testing.T) {
	// Arrange
	sender := &stubSender{rowIDs: []int{10, 11}}
	insert := seedlingpgx.InsertBatch(`INSERT INTO users (company_id, name) VALUES ($1, $2) RETURNING id`, userArgs, scanUserID)
	in := []user{{CompanyID: 1, Name: "alice"}, {CompanyID: 2, Name: "bob"}}

	// Act
	got, err := insert(t.Context(), sender, in)
	// Assert
	if err != nil {
		t.Fatalf("InsertBatch: %v", err)
	}
	if len(sender.batches) != 1 {
		t.Fatalf("got %d batches, want one round trip", len(sender.batches))
	}
	if want := [][]any{{1, "alice"}, {2, "bob"}}; !reflect.DeepEqual(queuedArgs(sender.batches[0]), want) {
		t.Fatalf("got queued args %v, want %v", queuedArgs(sender.batches[0]), want)
	}
	want := []user{{ID: 10, CompanyID: 1, Name: "alice"}, {ID: 11, CompanyID: 2, Name: "bob"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if in[0].ID != 0 {
		t.Fatal("InsertBatch must not modify the records it was given")
	}
	if sender.closed != 1 {
		t.Fatalf("got %d Close calls, want 1", sender.closed)
	}
}

func TestInsertBatch_NilScanExecutesEachStatement(t *testing.T) {
	// Arrange
	sender := &stubSender{}
	insert := seedlingpgx.InsertBatch[user](`INSERT INTO users (id, company_id, name) VALUES ($1, $2, $3)`,
		func(v user) []any { return []any{v.ID, v.CompanyID, v.Name} }, nil)
	in := []user{{ID: 7, CompanyID: 1, Name: "alice"}}

	// Act
	got, err := insert(t.Context(), sender, in)
	// Assert
	if err != nil {
		t.Fatalf("InsertBatch: %v", err)
	}
	if !reflect.DeepEqual(got, in) {
		t.Fatalf("got %+v, want the records as given", got)
	}
}

func TestInsertBatch_ReportsFailingRecord(t *testing.T) {
	// Arrange
	stmtErr := errors.New("duplicate key")
	sender := &stubSender{rowIDs: []int{10, 11}, execErrs: []error{nil, stmtErr}, closeErr: errors.New("batch aborted")}
	insert := seedlingpgx.InsertBatch(`INSERT INTO users (company_id, name) VALUES ($1, $2) RETURNING id`, userArgs, scanUserID)

	// Act
	_, err := insert(t.Context(), sender, []user{{Name: "alice"}, {Name: "bob"}})

	// Assert
	if !errors.Is(err, stmtErr) {
		t.Fatalf("got %v, want the statement error", err)
	}
	if !strings.Contains(err.Error(), "record 1 of 2") {
		t.Fatalf("got %q, want the failing record index", err)
	}
	if sender.closed != 1 {
		t.Fatalf("got %d Close calls, want 1", sender.closed)
	}
}

func TestInsertBatch_ReportsCloseError(t *testing.T) {
	// Arrange
	closeErr := errors.New("connection reset")
	sender := &stubSender{rowIDs: []int{10}, closeErr: closeErr}
	insert := seedlingpgx.InsertBatch(`INSERT INTO users (company_id, name) VALUES ($1, $2) RETURNING id`, userArgs, scanUserID)

	// Act
	_, err := insert(t.Context(), sender, []user{{Name: "alice"}})

	// Assert
	if !errors.Is(err, closeErr) {
		t.Fatalf("got %v, want the close error", err)
	}
}

func TestInsertBatch_RejectsHandleWithoutSendBatch(t *testing.T) {
	// Arrange
	insert := seedlingpgx.InsertBatch(`INSERT INTO users (company_id, name) VALUES ($1, $2) RETURNING id`, userArgs, scanUserID)

	// Act
	_, err := insert(t.Context(), struct{}{}, []user{{Name: "alice"}})

	// Assert
	if !errors.Is(err, seedlingpgx.ErrNotBatchSender) {
		t.Fatalf("got %v, want ErrNotBatchSender", err)
	}
}

func TestDeleteBatch_PipelinesOneStatementPerRecord(t *testing.T) {
	// Arrange
	sender := &stubSender{}
	del := seedlingpgx.DeleteBatch(`DELETE FROM users WHERE id = $1`, func(v user) []any { return []any{v.ID} })

	// Act
	err := del(t.Context(), sender, []user{{ID: 1}, {ID: 2}})
	// Assert
	if err != nil {
		t.Fatalf("DeleteBatch: %v", err)
	}
	if len(sender.batches) != 1 {
		t.Fatalf("got %d batches, want one round trip", len(sender.batches))
	}
	if want := [][]any{{1}, {2}}; !reflect.DeepEqual(queuedArgs(sender.batches[0]), want) {
		t.Fatalf("got queued args %v, want %v", queuedArgs(sender.batches[0]), want)
	}
}

func TestDeleteBatch_ReportsFailingRecord(t *testing.T) {
	// Arrange
	stmtErr := errors.New("lock timeout")
	sender := &stubSender{execErrs: []error{nil, stmtErr}}
	del := seedlingpgx.DeleteBatch(`DELETE FROM users WHERE id = $1`, func(v user) []any { return []any{v.ID} })

	// Act
	err := del(t.Context(), sender, []user{{ID: 1}, {ID: 2}})

	// Assert
	if !errors.Is(err, stmtErr) || !strings.Contains(err.Error(), "record 1 of 2") {
		t.Fatalf("got %v, want the statement error for record 1", err)
	}
}
