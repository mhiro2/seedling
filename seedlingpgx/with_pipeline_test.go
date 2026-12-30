package seedlingpgx_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/mhiro2/seedling/seedlingpgx"
)

// stubPool hands out tx for the batch that begins a transaction, as
// pgxpool.Pool does.
type stubPool struct {
	stubSender
	tx *stubPoolTx
}

func (p *stubPool) SendBatch(ctx context.Context, b *pgx.Batch) pgx.BatchResults {
	return stubPoolResults{BatchResults: p.stubSender.SendBatch(ctx, b), tx: p.tx}
}

type stubPoolResults struct {
	pgx.BatchResults
	tx pgx.Tx
}

func (r stubPoolResults) Tx() pgx.Tx { return r.tx }

// stubPoolTx is a transaction that records what runs on it.
type stubPoolTx struct {
	stubTx
	handle stubHandle
}

func (tx *stubPoolTx) SendBatch(ctx context.Context, b *pgx.Batch) pgx.BatchResults {
	return tx.handle.SendBatch(ctx, b)
}

func (tx *stubPoolTx) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	return tx.handle.Exec(ctx, sql, args...)
}

func TestWithPipeline_BeginsWithTheFirstRoundTrip(t *testing.T) {
	// Arrange
	pool := &stubPool{tx: &stubPoolTx{}}

	t.Run("test using the pipeline", func(t *testing.T) {
		p := seedlingpgx.WithPipeline(t, pool)

		// Act
		p.Queue("INSERT a")
		p.Queue("INSERT b")
		firstErr := p.Flush(t.Context())
		p.Queue("INSERT c")
		secondErr := p.Flush(t.Context())

		// Assert
		if firstErr != nil || secondErr != nil {
			t.Fatalf("Flush: %v, %v", firstErr, secondErr)
		}
	})

	// Assert
	if len(pool.batches) != 1 {
		t.Fatalf("got %d batches on the pool, want only the first", len(pool.batches))
	}
	if got, want := queuedSQL(pool.batches[0]), []string{"begin", "INSERT a", "INSERT b"}; !slices.Equal(got, want) {
		t.Fatalf("first batch = %v, want %v", got, want)
	}
	if onTx := pool.tx.handle.batches; len(onTx) != 1 || !slices.Equal(queuedSQL(onTx[0]), []string{"INSERT c"}) {
		t.Fatalf("got %d batches on the transaction, want one with the later insert", len(onTx))
	}
	if pool.tx.rollbackCalls != 1 {
		t.Fatalf("got %d rollbacks, want 1", pool.tx.rollbackCalls)
	}
}

func TestWithPipeline_UnusedPipelineBeginsNothing(t *testing.T) {
	// Arrange
	pool := &stubPool{tx: &stubPoolTx{}}

	// Act
	t.Run("test not using the pipeline", func(t *testing.T) {
		if err := seedlingpgx.WithPipeline(t, pool).Flush(t.Context()); err != nil {
			t.Fatalf("Flush: %v", err)
		}
	})

	// Assert
	if len(pool.batches) != 0 || pool.tx.rollbackCalls != 0 {
		t.Fatalf("got %d batches and %d rollbacks, want none", len(pool.batches), pool.tx.rollbackCalls)
	}
}

func TestWithPipeline_DirectStatementBeginsFirst(t *testing.T) {
	// Arrange
	pool := &stubPool{tx: &stubPoolTx{}}
	p := seedlingpgx.WithPipeline(t, pool)

	// Act
	_, err := p.Exec(t.Context(), "UPDATE a")
	// Assert
	if err != nil {
		t.Fatalf("Exec: %v", err)
	}
	if len(pool.batches) != 1 || !slices.Equal(queuedSQL(pool.batches[0]), []string{"begin"}) {
		t.Fatalf("got %d batches on the pool, want one that only begins", len(pool.batches))
	}
	if want := []string{"UPDATE a"}; !slices.Equal(pool.tx.handle.direct, want) {
		t.Fatalf("statements on the transaction = %v, want %v", pool.tx.handle.direct, want)
	}
}

func TestWithPipeline_SendBatchHidesTheBeginResult(t *testing.T) {
	// Arrange: result 0 belongs to BEGIN, result 1 to the caller's statement.
	ownErr := errors.New("unique violation")
	pool := &stubPool{
		stubSender: stubSender{rowIDs: []int{0, 42, 43}, execErrs: []error{nil, nil, ownErr}},
		tx:         &stubPoolTx{},
	}
	p := seedlingpgx.WithPipeline(t, pool)
	b := &pgx.Batch{}
	b.Queue("INSERT a RETURNING id")
	b.Queue("INSERT b RETURNING id")

	// Act
	results := p.SendBatch(t.Context(), b)
	var id int
	firstErr := results.QueryRow().Scan(&id)
	secondErr := results.QueryRow().Scan(new(int))
	flushErr := p.Flush(t.Context())

	// Assert
	if firstErr != nil || id != 42 {
		t.Fatalf("got id %d and error %v, want 42", id, firstErr)
	}
	if !errors.Is(secondErr, ownErr) {
		t.Fatalf("got %v, want the statement's own error", secondErr)
	}
	if flushErr != nil {
		t.Fatalf("got %v from Flush, want nil because no queued statement was lost", flushErr)
	}
}

func TestPipeline_TxReturnsTheTransaction(t *testing.T) {
	// Arrange
	pool := &stubPool{tx: &stubPoolTx{}}
	p := seedlingpgx.WithPipeline(t, pool)
	p.Queue("INSERT a")

	// Act
	tx, err := p.Tx(t.Context())
	_, poolErr := seedlingpgx.NewPipeline(&stubHandle{}).Tx(t.Context())

	// Assert
	if err != nil || tx != pgx.Tx(pool.tx) {
		t.Fatalf("got %v and error %v, want the transaction the pipeline began", tx, err)
	}
	if p.Len() != 0 || len(pool.batches) != 1 {
		t.Fatalf("got %d statements queued and %d batches, want the queue sent", p.Len(), len(pool.batches))
	}
	if poolErr == nil {
		t.Fatal("got no error for a pipeline that does not run on a transaction")
	}
}
