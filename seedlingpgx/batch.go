package seedlingpgx

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/mhiro2/seedling"
)

// BatchSender is the pgx handle a batch callback pipelines its statements
// through: a pgx.Tx, *pgx.Conn, or *pgxpool.Pool.
type BatchSender interface {
	SendBatch(ctx context.Context, b *pgx.Batch) pgx.BatchResults
}

// ErrNotBatchSender reports that a batch callback was handed a DBTX that
// cannot send a pgx batch.
var ErrNotBatchSender = errors.New("seedlingpgx: DBTX does not implement SendBatch")

// InsertBatch returns a [seedling.Blueprint.InsertBatch] callback that queues
// query once per record and sends them all in one pipelined round trip. The
// query is the single-row INSERT the blueprint's Insert would run; args
// returns its arguments for a record.
//
// With a non-nil scan, each statement's row is passed to scan together with
// its record, and scan returns the record as inserted, typically with the
// RETURNING columns scanned into it. With a nil scan, each statement is
// executed for its effect and the records are returned as given, which suits
// tables whose keys the records already carry; on a [Pipeline] the statements
// are then only queued, so they ride along with the next round trip.
//
//	blueprints.User.InsertBatch = seedlingpgx.InsertBatch(
//	    `INSERT INTO users (company_id, name) VALUES ($1, $2) RETURNING id`,
//	    func(v User) []any { return []any{v.CompanyID, v.Name} },
//	    func(row pgx.Row, v User) (User, error) { return v, row.Scan(&v.ID) },
//	)
//
// Every record gets its own statement, so the rows come back matched to their
// records with no reliance on the order of a multi-row RETURNING. pgx sends a
// batch as one implicit transaction, and inside an explicit transaction a
// failed statement aborts it, so a failed statement leaves none of the call's
// rows behind. An error scan returns after its statement succeeded does not
// undo the batch: outside a transaction its rows stay written, and since a
// failed call records none of its records for cleanup, keep scan to scanning
// the RETURNING columns or run the test in a transaction.
func InsertBatch[T any](query string, args func(T) []any, scan func(row pgx.Row, v T) (T, error)) func(context.Context, seedling.DBTX, []T) ([]T, error) {
	return func(ctx context.Context, db seedling.DBTX, vs []T) (_ []T, err error) {
		if p, ok := db.(*Pipeline); ok && scan == nil {
			queueAll(p, query, args, vs)
			return vs, nil
		}
		results, err := sendBatch(ctx, db, query, args, vs)
		if err != nil {
			return nil, err
		}
		defer closeResults(results, &err)

		out := slices.Clone(vs)
		for i := range out {
			if scan == nil {
				if _, err := results.Exec(); err != nil {
					return nil, fmt.Errorf("seedlingpgx: insert record %d of %d: %w", i, len(vs), err)
				}
				continue
			}
			if out[i], err = scan(results.QueryRow(), out[i]); err != nil {
				return nil, fmt.Errorf("seedlingpgx: insert record %d of %d: %w", i, len(vs), err)
			}
		}
		return out, nil
	}
}

// DeleteBatch returns a [seedling.Blueprint.DeleteBatch] callback that queues
// query once per record and sends them all in one pipelined round trip. The
// query is the single-row DELETE the blueprint's Delete would run; args
// returns its arguments for a record. On a [Pipeline] the statements are only
// queued, so they ride along with the next round trip.
//
//	blueprints.User.DeleteBatch = seedlingpgx.DeleteBatch(
//	    `DELETE FROM users WHERE id = $1`,
//	    func(v User) []any { return []any{v.ID} },
//	)
func DeleteBatch[T any](query string, args func(T) []any) func(context.Context, seedling.DBTX, []T) error {
	return func(ctx context.Context, db seedling.DBTX, vs []T) (err error) {
		if p, ok := db.(*Pipeline); ok {
			queueAll(p, query, args, vs)
			return nil
		}
		results, err := sendBatch(ctx, db, query, args, vs)
		if err != nil {
			return err
		}
		defer closeResults(results, &err)

		for i := range vs {
			if _, err := results.Exec(); err != nil {
				return fmt.Errorf("seedlingpgx: delete record %d of %d: %w", i, len(vs), err)
			}
		}
		return nil
	}
}

// sendBatch queues query once per record and sends the batch through db.
func sendBatch[T any](ctx context.Context, db seedling.DBTX, query string, args func(T) []any, vs []T) (pgx.BatchResults, error) {
	sender, ok := db.(BatchSender)
	if !ok {
		return nil, fmt.Errorf("%w: got %T", ErrNotBatchSender, db)
	}
	batch := &pgx.Batch{}
	for _, v := range vs {
		batch.Queue(query, args(v)...)
	}
	return sender.SendBatch(ctx, batch), nil
}

// queueAll queues query once per record on p.
func queueAll[T any](p *Pipeline, query string, args func(T) []any, vs []T) {
	for _, v := range vs {
		p.Queue(query, args(v)...)
	}
}

// closeResults closes the batch results, reporting a close error only when
// reading them succeeded.
func closeResults(results pgx.BatchResults, err *error) {
	if closeErr := results.Close(); closeErr != nil && *err == nil {
		*err = fmt.Errorf("seedlingpgx: close batch: %w", closeErr)
	}
}
