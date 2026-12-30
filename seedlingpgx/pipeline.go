package seedlingpgx

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Handle is the pgx handle a [Pipeline] runs on: a pgx.Tx, *pgx.Conn, or
// *pgxpool.Pool.
type Handle interface {
	BatchSender
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	CopyFrom(ctx context.Context, tableName pgx.Identifier, columnNames []string, rowSrc pgx.CopyFromSource) (int64, error)
}

// Pipeline is a database handle that defers statements and sends them
// together, so a whole seedling plan can reach PostgreSQL in one round trip.
//
// The [InsertBatch] callbacks built with a nil scan function, and the
// [DeleteBatch] callbacks, queue their statements on a Pipeline instead of
// sending them. Pipeline implements [seedling.Flusher], so seedling sends the
// queued statements once after the last callback of an insert or cleanup.
// Every other use of the handle sends the queued statements first: SendBatch
// in the same round trip as its own batch, and Exec, Query, QueryRow, and
// CopyFrom as a round trip of their own before they run. Insert callbacks
// written against Exec / Query / QueryRow, such as sqlc's, therefore keep
// working on a Pipeline. A queued statement that fails while being sent
// early fails that call and is reported again by the next Flush, so seedling
// learns that the statements it deferred were not written.
//
//	tx := seedlingpgx.WithTx(t, pool)
//	task := seedling.InsertOne[Task](t, seedlingpgx.NewPipeline(tx)).Root()
//
// Nothing has to be read back from a queued statement, so it only suits
// records whose keys are set before they are inserted, such as UUIDs drawn
// from the seedling.Scope in Defaults. pgx sends each round trip as one
// implicit transaction, and inside an explicit transaction a failed statement
// aborts it.
//
// A Pipeline is not safe for concurrent use.
type Pipeline struct {
	db      Handle      // nil while begin is set
	begin   BatchSender // starts the transaction with the first round trip, then nil
	pending []queuedStatement
	sendErr error // failure of an early send, reported by the next Flush
}

type queuedStatement struct {
	sql  string
	args []any
}

// NewPipeline returns a Pipeline that sends its statements through db.
func NewPipeline(db Handle) *Pipeline {
	return &Pipeline{db: db}
}

// WithPipeline returns a Pipeline on a transaction of its own, which it rolls
// back during test cleanup. The transaction begins as part of the first round
// trip instead of costing one, so an insert whose records carry preset keys
// takes a single round trip including BEGIN, once pgx has prepared its
// statements on the connection. db is a *pgxpool.Pool or
// *pgx.Conn; for a transaction that is already open, use [NewPipeline].
//
//	db := seedlingpgx.WithPipeline(t, pool)
//	task := seedling.InsertOne[Task](t, db).Root()
//	// run the code under test on db, or on the pgx.Tx db.Tx returns
func WithPipeline(tb testing.TB, db BatchSender) *Pipeline {
	tb.Helper()

	if _, ok := db.(pgx.Tx); ok {
		tb.Fatal("seedlingpgx: WithPipeline begins its own transaction; use NewPipeline for an open pgx.Tx")
	}
	p := &Pipeline{begin: db}
	tb.Cleanup(func() {
		if tx, ok := p.db.(pgx.Tx); ok {
			rollback(tb, tx)
		}
	})
	return p
}

// Tx sends the queued statements and returns the transaction the pipeline runs
// on, beginning it if needed, for code that takes a pgx.Tx. It fails when the
// pipeline was created with [NewPipeline] on a handle that is not a pgx.Tx.
func (p *Pipeline) Tx(ctx context.Context) (pgx.Tx, error) {
	if err := p.sendEarly(ctx); err != nil {
		return nil, err
	}
	tx, ok := p.db.(pgx.Tx)
	if !ok {
		return nil, fmt.Errorf("seedlingpgx: pipeline runs on %T, not on a transaction", p.db)
	}
	return tx, nil
}

// Queue defers a statement until the next round trip.
func (p *Pipeline) Queue(sql string, args ...any) {
	p.pending = append(p.pending, queuedStatement{sql: sql, args: args})
}

// Len returns the number of statements waiting for the next round trip.
func (p *Pipeline) Len() int {
	return len(p.pending)
}

// Flush sends the queued statements in one round trip and reports the first
// statement that failed, or a failure of an early send since the last Flush.
// It sends nothing when no statement is queued. The queue is emptied either
// way.
func (p *Pipeline) Flush(ctx context.Context) error {
	earlier := p.sendErr
	p.sendErr = nil
	if len(p.pending) == 0 {
		return earlier
	}
	return errors.Join(earlier, p.send(ctx))
}

// send sends the queued statements in one round trip, which also begins a
// transaction that has not started.
func (p *Pipeline) send(ctx context.Context) error {
	results := p.sendBatch(ctx, p.takePending())
	if err := results.Close(); err != nil {
		return fmt.Errorf("seedlingpgx: flush pipeline: %w", err)
	}
	return nil
}

// sendEarly sends the queued statements ahead of a direct statement and
// remembers a failure for the next Flush.
func (p *Pipeline) sendEarly(ctx context.Context) error {
	if len(p.pending) == 0 && p.begin == nil {
		return nil
	}
	if err := p.send(ctx); err != nil {
		p.sendErr = err
		return err
	}
	return nil
}

// SendBatch sends the queued statements followed by b in one round trip. The
// returned results cover b's statements only; reading the first of them
// reports a queued statement that failed. A batch begun with
// [pgx.Batch.BeginTx] must not be sent while statements are queued, nor
// through a pipeline from [WithPipeline].
func (p *Pipeline) SendBatch(ctx context.Context, b *pgx.Batch) pgx.BatchResults {
	if len(p.pending) == 0 && p.begin == nil {
		return p.db.SendBatch(ctx, b)
	}
	queued := len(p.pending)
	combined := p.takePending()
	deferred := combined.Len()
	for _, q := range b.QueuedQueries {
		combined.Queue(q.SQL, q.Arguments...).Fn = q.Fn
	}
	return &pipelineResults{
		BatchResults: p.sendBatch(ctx, combined),
		pipeline:     p,
		deferred:     deferred,
		// Without queued statements there is nothing the next Flush could
		// report as not written.
		remembered: queued == 0,
	}
}

// sendBatch sends a batch made by takePending, moving the pipeline onto the
// transaction the batch begins.
func (p *Pipeline) sendBatch(ctx context.Context, b *pgx.Batch) pgx.BatchResults {
	if p.begin == nil {
		return p.db.SendBatch(ctx, b)
	}
	results := p.begin.SendBatch(ctx, b)
	p.db, p.begin = results.Tx(), nil
	return results
}

// Exec sends the queued statements, then executes sql.
func (p *Pipeline) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if err := p.sendEarly(ctx); err != nil {
		return pgconn.CommandTag{}, err
	}
	tag, err := p.db.Exec(ctx, sql, args...)
	if err != nil {
		return tag, fmt.Errorf("seedlingpgx: exec: %w", err)
	}
	return tag, nil
}

// Query sends the queued statements, then runs sql.
func (p *Pipeline) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	if err := p.sendEarly(ctx); err != nil {
		return nil, err
	}
	rows, err := p.db.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("seedlingpgx: query: %w", err)
	}
	return rows, nil
}

// QueryRow sends the queued statements, then runs sql.
func (p *Pipeline) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if err := p.sendEarly(ctx); err != nil {
		return errRow{err: err}
	}
	return p.db.QueryRow(ctx, sql, args...)
}

// CopyFrom sends the queued statements, then copies rowSrc into tableName.
func (p *Pipeline) CopyFrom(ctx context.Context, tableName pgx.Identifier, columnNames []string, rowSrc pgx.CopyFromSource) (int64, error) {
	if err := p.sendEarly(ctx); err != nil {
		return 0, err
	}
	n, err := p.db.CopyFrom(ctx, tableName, columnNames, rowSrc)
	if err != nil {
		return n, fmt.Errorf("seedlingpgx: copy from: %w", err)
	}
	return n, nil
}

// takePending moves the queued statements into a new batch, behind the BEGIN of
// a transaction that has not started.
func (p *Pipeline) takePending() *pgx.Batch {
	batch := &pgx.Batch{}
	if p.begin != nil {
		batch.BeginTx(pgx.TxOptions{})
	}
	for _, q := range p.pending {
		batch.Queue(q.sql, q.args...)
	}
	p.pending = nil
	return batch
}

// pipelineResults hides the results of the queued statements a SendBatch
// carried in front of the caller's batch. The batch runs as one transaction,
// so a failure anywhere in it means the queued statements were not written
// either. The first failure it reports, through its own methods or the rows
// it returns, is remembered for the pipeline's next Flush; later failures of
// the same batch, such as Close returning the same error again, are not, so
// Flush reports a batch once.
type pipelineResults struct {
	pgx.BatchResults
	pipeline   *Pipeline
	deferred   int // results in front of the caller's batch not read yet
	err        error
	remembered bool // no failure of this batch is left to hand to the pipeline
}

// remember records the batch's first failure for the pipeline's next Flush.
func (r *pipelineResults) remember(err error) {
	if err == nil || r.remembered {
		return
	}
	r.remembered = true
	r.pipeline.sendErr = fmt.Errorf("seedlingpgx: batch carrying queued statements: %w", err)
}

func (r *pipelineResults) skipDeferred() error {
	for r.deferred > 0 && r.err == nil {
		r.deferred--
		if _, err := r.BatchResults.Exec(); err != nil {
			r.err = fmt.Errorf("seedlingpgx: queued statement: %w", err)
			r.remember(err)
		}
	}
	return r.err
}

func (r *pipelineResults) Exec() (pgconn.CommandTag, error) {
	if err := r.skipDeferred(); err != nil {
		return pgconn.CommandTag{}, err
	}
	tag, err := r.BatchResults.Exec()
	if err != nil {
		r.remember(err)
		return tag, fmt.Errorf("seedlingpgx: exec: %w", err)
	}
	return tag, nil
}

func (r *pipelineResults) Query() (pgx.Rows, error) {
	if err := r.skipDeferred(); err != nil {
		return nil, err
	}
	rows, err := r.BatchResults.Query()
	if err != nil {
		r.remember(err)
		return nil, fmt.Errorf("seedlingpgx: query: %w", err)
	}
	return rememberRows{Rows: rows, results: r}, nil
}

func (r *pipelineResults) QueryRow() pgx.Row {
	if err := r.skipDeferred(); err != nil {
		return errRow{err: err}
	}
	return rememberRow{Row: r.BatchResults.QueryRow(), results: r}
}

func (r *pipelineResults) Close() error {
	err := r.BatchResults.Close()
	r.remember(err)
	return err //nolint:wrapcheck // the batch's own error, as pgx reports it
}

// rememberRows remembers a failure observed through rows of a batch that
// carried queued statements.
type rememberRows struct {
	pgx.Rows
	results *pipelineResults
}

func (r rememberRows) Scan(dest ...any) error {
	err := r.Rows.Scan(dest...)
	r.results.remember(err)
	return err //nolint:wrapcheck // the rows' own error, as pgx reports it
}

func (r rememberRows) Err() error {
	err := r.Rows.Err()
	r.results.remember(err)
	return err //nolint:wrapcheck // the rows' own error, as pgx reports it
}

func (r rememberRows) Close() {
	r.Rows.Close()
	r.results.remember(r.Rows.Err())
}

// rememberRow remembers a failed Scan of a row from a batch that carried
// queued statements.
type rememberRow struct {
	pgx.Row
	results *pipelineResults
}

func (r rememberRow) Scan(dest ...any) error {
	err := r.Row.Scan(dest...)
	r.results.remember(err)
	return err //nolint:wrapcheck // the row's own error, as pgx reports it
}

// errRow is a pgx.Row whose Scan reports err.
type errRow struct {
	err error
}

func (r errRow) Scan(...any) error {
	return r.err
}
