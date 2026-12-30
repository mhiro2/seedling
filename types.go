package seedling

import "context"

// InsertLog holds information about a single insert operation performed by
// the executor. Use [WithInsertLog] to receive these entries during execution.
type InsertLog struct {
	// Step is the 1-based position in the execution order: wave by wave, the
	// records of one blueprint in a wave together.
	Step int

	// Blueprint is the blueprint name of the inserted record.
	Blueprint string

	// Table is the database table name.
	Table string

	// Provided is true when the record was supplied via [Use] (no INSERT executed).
	Provided bool

	// FKBindings describes the FK fields that were populated from parent fields
	// before this record was inserted.
	FKBindings []FKBinding
}

// FKBinding describes a single FK assignment made before an insert.
type FKBinding struct {
	// ChildField is the FK field on the inserted record.
	ChildField string

	// ParentBlueprint is the parent blueprint name.
	ParentBlueprint string

	// ParentTable is the parent table name.
	ParentTable string

	// ParentField is the referenced parent field name.
	ParentField string

	// Value is the PK value assigned to the FK field.
	Value any
}

// DBTX is an opaque database handle passed through to Blueprint Insert functions.
// seedling does not execute SQL directly; it delegates all database operations
// to user-provided Insert functions which can accept *sql.DB, *sql.Tx, pgx.Tx, etc.
// Callers and Insert callbacks must agree on the concrete handle type. seedling
// does not validate or convert db before invoking the callback.
type DBTX any

// Flusher is implemented by a [DBTX] that defers the statements callbacks
// queue on it and sends them together, such as seedlingpgx.Pipeline. When the
// handle an insert or cleanup runs on is a Flusher, seedling calls Flush once
// after the last callback, so a plan whose callbacks only queue statements
// reaches the database in a single round trip. Flush also runs when a
// callback fails, so statements queued by earlier callbacks are not left
// behind for an unrelated later flush.
//
// A Flusher that sends queued statements early, for example ahead of a
// statement a callback runs directly, must report a failure of that early
// send from the next Flush, since seedling learns of failures only from it.
//
// A failed Flush fails the insert with [ErrInsertFailed] and keeps none of
// its records, since seedling cannot tell which statements were written:
// deleting a record whose insert failed could remove a row that already held
// its key. Run inserts on a deferring handle inside a transaction so a failure
// leaves nothing behind. A failed Flush fails a cleanup with
// [ErrDeleteFailed]; cleanup flushes once per result, and a [CleanupTracker]
// once for all its recorded inserts, and a failed cleanup flush counts none of
// the deletes it carried as done, so a later [CleanupTracker.CleanupE] retries
// them.
type Flusher interface {
	Flush(ctx context.Context) error
}

// RelationKind describes the type of relationship between blueprints.
type RelationKind string

const (
	// BelongsTo indicates a foreign key relationship where the child holds
	// a reference to a field on the parent (the primary key by default).
	BelongsTo RelationKind = "belongs_to"

	// HasMany indicates a one-to-many relationship where creating the parent
	// automatically creates N child records. The LocalField is the FK field
	// on the child blueprint that points back to the parent.
	HasMany RelationKind = "has_many"

	// ManyToMany indicates a relationship where creating the parent
	// automatically creates related records plus the join-table rows that link
	// them together. ThroughBlueprint identifies the join-table blueprint.
	ManyToMany RelationKind = "many_to_many"
)
