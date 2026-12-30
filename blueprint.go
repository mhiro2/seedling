package seedling

import "context"

// Blueprint describes how to create and insert a model of type T.
// T may be a struct or an unnamed pointer directly to a struct. Other pointer
// shapes, such as **User, *int, or a named pointer type, are rejected at
// registration time.
type Blueprint[T any] struct {
	// Name is the unique identifier for this blueprint (e.g. "task", "company").
	// Used for relation references (RefBlueprint) and Result.Node() lookups.
	Name string

	// Table is the database table name, used for debug output only.
	Table string

	// PKField is the Go struct field name of the primary key (e.g. "ID").
	// The executor reads this field from parent records to populate FK fields
	// on child records.
	PKField string

	// PKFields is the multi-column form of PKField for composite primary keys.
	// When set, its values are used in the given order.
	PKFields []string

	// Defaults returns a new instance of T with default field values.
	// This function is called exactly once per record creation and never during
	// registration, so sequences, random values, or I/O inside it are only
	// consumed by records that are actually planned. Always return a fresh value
	// — do not return a package-level variable.
	//
	// Defaults receives the [Scope] the record is planned in. Draw values that
	// must be unique, random, or time-based from it, so they stay unique and
	// reproducible across every record of a test:
	//
	//	Defaults: func(s *seedling.Scope) User {
	//	    return User{Email: s.Unique("user") + "@example.com", Role: "member"}
	//	}
	//
	// The returned value's dynamic type must equal T. For a pointer blueprint,
	// Defaults must return a non-nil pointer. When Defaults is omitted, a value
	// blueprint starts from its zero value and a pointer blueprint starts from a
	// newly allocated zero-value struct.
	Defaults func(s *Scope) T

	// Relations defines the dependencies of this blueprint.
	// Relations can point to parents via BelongsTo or auto-create children via HasMany.
	Relations []Relation

	// Traits defines named option presets that can be applied by name.
	// When a trait is defined here, callers can use BlueprintTrait("name")
	// without re-specifying the options each time. The registry copies this
	// map and its option slices, so later changes by the caller do not affect
	// registered traits.
	//
	//	Traits: map[string][]seedling.Option{
	//	    "admin": {seedling.Set("Role", "admin"), seedling.Set("Active", true)},
	//	}
	Traits map[string][]Option

	// Insert performs the actual database insertion and returns the inserted
	// record with the auto-generated primary key populated.
	// The returned value must have PKField set so that child records can
	// reference it via their FK fields. The callback is responsible for
	// handling the concrete DBTX type it expects.
	//
	//	Insert: func(ctx context.Context, db seedling.DBTX, v User) (User, error) {
	//	    return queries.InsertUser(ctx, db.(*sql.DB), v)
	//	}
	//
	// A blueprint needs Insert, InsertBatch, or both.
	Insert func(ctx context.Context, db DBTX, v T) (T, error)

	// InsertBatch inserts several records in one call, such as one multi-row
	// INSERT or one pipelined round trip, and returns them in the order given,
	// each with its primary key populated as Insert would. seedling inserts a
	// plan wave by wave, each wave holding the records whose parents earlier
	// waves inserted, and hands InsertBatch every record of the blueprint in a
	// wave, so an InsertMany of n records costs one call per blueprint and
	// dependency level instead of n round trips.
	//
	//	InsertBatch: func(ctx context.Context, db seedling.DBTX, vs []User) ([]User, error) {
	//	    return queries.InsertUsers(ctx, db.(*sql.DB), vs)
	//	}
	//
	// When a wave holds a single record and Insert is also set, Insert is used,
	// except on a [Flusher], where only InsertBatch can defer its statement.
	// A failed call completes none of its records, so make the call atomic,
	// for example by running the test in a transaction; rows a failed call did
	// write are not cleaned up.
	InsertBatch func(ctx context.Context, db DBTX, vs []T) ([]T, error)

	// Delete performs the actual database deletion for a previously inserted record.
	// This is optional and only required when using [Result.Cleanup] or [Result.CleanupE].
	// The value passed to Delete is the fully populated record as returned by Insert,
	// so primary key fields are available for constructing the DELETE query.
	//
	//	Delete: func(ctx context.Context, db seedling.DBTX, v User) error {
	//	    return queries.DeleteUser(ctx, db.(*sql.DB), v.ID)
	//	}
	//
	// Cleanup needs Delete, DeleteBatch, or both.
	Delete func(ctx context.Context, db DBTX, v T) error

	// DeleteBatch deletes several previously inserted records in one call,
	// such as one DELETE ... WHERE id = ANY($1). Cleanup deletes a graph wave
	// by wave in reverse, children first, and hands DeleteBatch every record
	// of the blueprint in a wave, so tearing down an InsertMany of n records
	// costs one call per blueprint and level instead of n round trips.
	//
	//	DeleteBatch: func(ctx context.Context, db seedling.DBTX, vs []User) error {
	//	    return queries.DeleteUsers(ctx, db.(*sql.DB), userIDs(vs))
	//	}
	//
	// When a wave holds a single record and Delete is also set, Delete is
	// used, except on a [Flusher]. A failed call counts none of its records as deleted, so a later
	// cleanup retries all of them.
	DeleteBatch func(ctx context.Context, db DBTX, vs []T) error
}
