//go:build integration

package postgres_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/mhiro2/seedling"
	"github.com/mhiro2/seedling/integration/postgres/testutil"
	"github.com/mhiro2/seedling/seedlingpgx"
	"github.com/mhiro2/seedling/seedlingtest"
)

// insertPath is one way of writing a plan to PostgreSQL. insert runs one
// InsertManyE of n tasks in a transaction it rolls back, and returns how many
// network round trips the inserts took, BEGIN and ROLLBACK excluded.
type insertPath struct {
	name   string
	insert func(ctx context.Context, b *testing.B, n int) int
}

// BenchmarkPostgresInsertPaths compares the round trips and time of inserting
// InsertMany[Task] graphs (one task with its company, user, and project
// parents for n=1) one record at a time, through seedlingpgx batch callbacks,
// and through a seedlingpgx.Pipeline with preset keys:
//
//	make bench-postgres
func BenchmarkPostgresInsertPaths(b *testing.B) {
	h := testutil.NewHarness(b)
	conn := pgxConn(b, h)
	batchReg := pgxBatchRegistry()
	presetReg := pgxPresetRegistry()

	paths := []insertPath{
		{name: "per-record", insert: func(ctx context.Context, b *testing.B, n int) int {
			b.Helper()
			tx, err := h.DB.BeginTx(ctx, nil)
			if err != nil {
				b.Fatalf("begin: %v", err)
			}
			defer func() { _ = tx.Rollback() }()
			result, err := seedling.NewSession[seedlingtest.Task](h.Registry).InsertManyE(ctx, tx, n)
			if err != nil {
				b.Fatalf("insert: %v", err)
			}
			return len(result.All()) // one INSERT ... RETURNING per record
		}},
		{name: "insert-batch", insert: func(ctx context.Context, b *testing.B, n int) int {
			b.Helper()
			tx := &countingTx{Tx: beginPgx(ctx, b, conn)}
			defer func() { _ = tx.Rollback(ctx) }()
			if _, err := seedling.NewSession[seedlingtest.Task](batchReg).InsertManyE(ctx, tx, n); err != nil {
				b.Fatalf("insert: %v", err)
			}
			return tx.batches
		}},
		{name: "pipeline", insert: func(ctx context.Context, b *testing.B, n int) int {
			b.Helper()
			tx := &countingTx{Tx: beginPgx(ctx, b, conn)}
			defer func() { _ = tx.Rollback(ctx) }()
			if _, err := seedling.NewSession[seedlingtest.Task](presetReg).InsertManyE(ctx, seedlingpgx.NewPipeline(tx), n); err != nil {
				b.Fatalf("insert: %v", err)
			}
			return tx.batches
		}},
	}

	for _, n := range []int{1, 100, 1000} {
		for _, path := range paths {
			b.Run(fmt.Sprintf("n=%d/%s", n, path.name), func(b *testing.B) {
				ctx := b.Context()
				roundTrips := 0
				for b.Loop() {
					roundTrips += path.insert(ctx, b, n)
				}
				b.ReportMetric(float64(roundTrips)/float64(b.N), "roundtrips/op")
			})
		}
	}
}

func beginPgx(ctx context.Context, b *testing.B, conn *pgx.Conn) pgx.Tx {
	b.Helper()
	tx, err := conn.Begin(ctx)
	if err != nil {
		b.Fatalf("begin: %v", err)
	}
	return tx
}
