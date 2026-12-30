---
name: seedling-test-setup
description: Write Go tests using seedling to insert, customize, and clean up test data with blueprints.
---

# seedling test setup

Use this skill when a Go test needs to insert fixture data via seedling blueprints that are already registered.

The snippets below use the package-level helpers (`seedling.InsertOne`, `seedling.InsertMany`, `seedling.Build`, ...), which read the global registry. In real tests prefer a test-local registry: call the project's `testutil.NewRegistry()`, which registers the seedling-gen `NewBlueprints()` after hand-written customization (or `seedling.NewRegistry()` + `seedling.MustRegisterTo`), and invoke the same methods on `seedling.NewSession[T](reg)`; see "Session API" below. This matches the README Quick Start and the Guide.

## Core API

### Insert a single record

```go
result := seedling.InsertOne[User](t, db)
user := result.Root()
```

`InsertOne` resolves all required `BelongsTo` parents automatically. It fails the test on error. Use `InsertOneE` for the error-returning variant.

### Insert many records

```go
batch := seedling.InsertMany[User](t, db, 5)
batch.Roots()          // []User
batch.MustRootAt(0)    // User at index 0
```

`InsertMany` returns `BatchResult[T]`, like `InsertManyE`. Use `BuildMany` to plan a batch without inserting it.

For large batches, give the blueprint an `InsertBatch func(ctx, db, []T) ([]T, error)` callback (alongside or instead of `Insert`). seedling inserts wave by wave and passes every record of the blueprint in a wave to one call, so `InsertMany` costs one round trip per blueprint and dependency level. Return the records in input order with their keys set.

### Guard fixture size

```go
plan := seedling.Build[Task](t)
if got := plan.Snapshot().Inserts(); got != 5 {
    t.Fatalf("task fixture inserts %d records, want 5:\n%s", got, plan.DebugString())
}
seedling.InsertOne[Task](t, db, seedling.MaxNodes(10)) // fails with ErrTooManyNodes past 10 records
```

`Snapshot` lists every planned record with its table, relation path, reason, and whether it is shared or passed with `Use`.

### Cleanup

`Result` and `BatchResult` both provide `Cleanup` that deletes inserted records in reverse dependency order:

```go
result := seedling.InsertOne[User](t, db)
t.Cleanup(func() { result.Cleanup(t, db) })
```

`Cleanup` uses a bounded context that remains active while test cleanup callbacks run. Its budget follows the test deadline; `seedling.WithCleanupTimeout(d)` overrides it.

`Cleanup` / `CleanupE` require a `Delete` or `DeleteBatch` callback on every blueprint in the inserted graph (root and all auto-inserted parents; `Use`'d records are exempt). `DeleteBatch func(ctx, db, []T) error` receives every record of the blueprint in one dependency wave, so large batches clean up in a few calls. All callbacks are checked before any row is removed, so a missing one fails with `ErrDeleteNotDefined` without deleting anything. `seedling-gen` emits `Delete` for `gorm` and `ent` always, and for `sqlc` only when the queries define a unique `Delete<Table>` / `Delete<Model>` query; `sql` and `atlas` output has no `Delete`, so write it by hand before relying on `Cleanup`.

When using transaction rollback (recommended), explicit cleanup is unnecessary.

When the code under test reads the database over its own connection (HTTP servers, workers) and the test must commit, use `AutoCleanup` instead of cleaning up each result:

```go
seedling.AutoCleanup(t, db)
task := seedling.InsertOne[Task](t, db).Root()
```

Every testing API for `t` and its subtests is recorded, including partial inserts that fail the test, and deleted newest first when `t` finishes. `Use`'d records are never deleted, and a blueprint without `Delete` fails before anything is inserted. Pass the returned tracker with `seedling.WithCleanup(tracker)` (or `Session.WithCleanup` / `Scenario.WithCleanup`) to record error-returning inserts too.

## Customization options

### Set — override a field

```go
seedling.InsertOne[User](t, db, seedling.Set("Email", "test@example.com"))
```

### Use — reuse an existing record

```go
org := getExistingOrg()
seedling.InsertOne[User](t, db, seedling.Use("organization", org))
```

The `Use`'d record is not inserted by seedling and is skipped during cleanup.

### Ref — customize an auto-created relation

```go
seedling.InsertOne[User](t, db,
    seedling.Ref("organization", seedling.Set("Name", "Acme")),
)
```

`Ref` also activates optional relations that are skipped by default. Several `Ref`s to the same relation merge in written order. Root-only options (`WithContext`, `AfterInsert`, `AfterInsertE`, `WithInsertLog`, `Only`) are rejected under `Ref`.

### Count / At / Each / Through — shape has-many and many-to-many records

```go
seedling.InsertOne[Order](t, db,
    seedling.Ref("items",
        seedling.Count(3),                                    // replaces Relation.Count
        seedling.At(1, seedling.Set("Status", "cancelled")), // only the second item
    ),
)

seedling.InsertOne[Member](t, db,
    seedling.Use("roles", []Role{admin, viewer}), // existing roles: only join rows are inserted
    seedling.Ref("roles", seedling.At(1, seedling.Through(seedling.Set("ExpiresAt", deadline)))),
)
```

`Count` must sit directly under `Ref`. `At` / `Each` / `Through` are valid only inside the `Ref` of a has-many or many-to-many relation (`Through` only for many-to-many). `Ref` options that leave the relation with zero records, or an `At` index outside `Count`, are rejected. Has-many relations do not accept `Use`.

### Scenario / Link — share one record across several paths

```go
s := seedling.NewScenario(reg)
company := seedling.Add[Company](s)
project := seedling.Add[Project](s, seedling.Link("company", company))
assignee := seedling.Add[User](s, seedling.Link("company", company))
task := seedling.Add[Task](s, seedling.Link("project", project), seedling.Link("assignee", assignee))

result := s.Insert(t, db)
got := task.Get(result) // read back by handle, not by blueprint name
```

Records of any blueprint can be mixed in one scenario. Nothing is shared unless `Link` says so, `Link` may only point at a record added earlier (also under `Ref`), and it is rejected outside `Add`. Prefer this over inserting the shared parent first and passing it to several `Use` calls.

### Omit — skip an optional relation

```go
seedling.InsertOne[User](t, db, seedling.Omit("profile"))
```

### With — type-safe struct mutation

```go
seedling.InsertOne[User](t, db, seedling.With(func(u *User) {
    u.Active = true
}))
```

### BlueprintTrait — apply a named trait

```go
seedling.InsertOne[User](t, db, seedling.BlueprintTrait("admin"))
```

`Defaults` receives a `*seedling.Scope`. Use `s.Unique("user")`, `s.Seq(name)`, `s.Rand()`, and `s.Now()` there for values that must be unique, random, or time-based: the testing APIs share `seedling.TestScope(t)` across every insert of a test, so `UNIQUE` columns do not collide and values repeat across runs. Error-returning APIs need `seedling.InScope(seedling.TestScope(t))` to join that scope.

Traits are defined in the blueprint's `Traits` map. A trait expands in place, so it behaves exactly like writing its options at that position: `Set` written after `BlueprintTrait` overrides the trait, and `BlueprintTrait` written after `Set` overrides the explicit value. A trait may also carry `WithContext`, or `Seq` / `SeqRef` / `SeqUse` for use with `InsertMany`. Whatever the written order, field values are applied as `Defaults` → `Generate` → `Set` → `With`. Every insert path (`InsertOne`, `InsertMany`, `Build`, and the fluent builder) resolves options the same way.

### Seq — per-record sequencing in InsertMany

```go
seedling.InsertMany[User](t, db, 3,
    seedling.Seq("Email", func(i int) string {
        return fmt.Sprintf("user%d@example.com", i)
    }),
)
```

## Generated typed builders (preferred with seedling-gen)

```go
f := testutil.NewFixtures(reg)

task := f.Task().
    Title("review").
    Assignee(f.User().Name("alice")). // only a UserBuilder compiles here
    Insert(t, db).
    Root()

order := f.Order().Items(f.Item(), f.Item().Status("cancelled")).Insert(t, db) // exactly two items
```

Builders are immutable values, so `base := f.User()` can be reused. Use `With(func(*Model))` for fields without a generated setter, `Apply(preset)` for typed reusable presets, `UseX` / `LinkX` for existing rows or scenario records, and `WithOptions(...)` only for options with no typed method.

## Fluent builder

Chain options for readability:

```go
result := seedling.For[User]().
    Set("Name", "Alice").
    Ref("organization", seedling.Set("Plan", "enterprise")).
    BlueprintTrait("admin").
    Insert(t, db)
```

## Transaction rollback pattern (recommended)

### database/sql

```go
func TestUser(t *testing.T) {
    tx := seedling.WithTx(t, db) // auto-rollback via t.Cleanup
    result := seedling.InsertOne[User](t, tx)
    // test logic using result.Root()
    // no cleanup needed — tx rolls back automatically
}
```

### pgx

```go
import "github.com/mhiro2/seedling/seedlingpgx"

func TestUser(t *testing.T) {
    t.Parallel()
    tx := seedlingpgx.WithTx(t, pool) // auto-rollback via t.Cleanup
    result := seedling.InsertOne[User](t, tx)
    // ...
}
```

`seedlingpgx.InsertBatch(query, args, scan)` and `seedlingpgx.DeleteBatch(query, args)` turn the single-row SQL of `Insert` / `Delete` into `InsertBatch` / `DeleteBatch` callbacks that pipeline one statement per record in a single round trip. For sqlc with `sql_package: pgx/v5`, generate them with `seedling-gen sqlc --pgx-batch` instead of writing them.

When records carry preset keys (e.g. `ID: s.UUID()` in `Defaults`), build `InsertBatch` with a nil scan and insert through `db := seedlingpgx.WithPipeline(t, pool)`: callbacks only queue statements, and seedling flushes once, so a whole `InsertOne` / `InsertMany` is one round trip that also begins the transaction rolled back at `t.Cleanup`. Pass `db` to code taking sqlc's `DBTX`, or `db.Tx(ctx)` to code taking a `pgx.Tx`; `NewPipeline(tx)` wraps a transaction that is already open. One `Pipeline` per test; it is not safe for concurrent use.

## Shared read-only fixtures

For reference data many tests point at but none changes, insert it once per package instead of once per test:

```go
acme := seedling.NewSession[Company](reg).Shared(db, seedling.Set("Name", "acme")) // in TestMain
company := acme.Get(t) // first call inserts through db (use an autocommitting *sql.DB / pool); later calls return a copy
seedling.InsertOne[User](t, tx, seedling.Use("company", company))
// TestMain, after m.Run(): acme.Close(ctx) deletes the rows (needs Delete or DeleteBatch)
```

Tests must not modify shared rows, and rows linked to them must be rolled back before `Close`.

## Parallel tests

DB-bound suites speed up most from `t.Parallel()` with one transaction per test (`seedling.WithTx(t, pool)` / `seedlingpgx.WithTx(t, pool)`). Registries, testing APIs, `AutoCleanup`, and `Shared` are concurrency-safe, and each test's `TestScope` namespaces `Unique` values. Size the pool for `go test -parallel`, use UUIDs (not `Scope.Seq`) for preset keys, and create one `seedlingpgx.Pipeline` per test.

## Accessing related records from results

```go
result := seedling.InsertOne[Task](t, db)
task := result.Root()

// By blueprint name: NodeResult exposes Name() and Value() (the inserted value as any)
node, ok := result.Node("User")
if ok {
    user := node.Value().(User)
    t.Logf("%s inserted with ID %d", node.Name(), user.ID)
}

// Type-safe extraction
user := seedling.MustNodeAs[User](result, "User")       // panics if missing or wrong type
user, ok, err := seedling.NodeAs[User](result, "User")  // ok=false when missing, err on type mismatch
```

## Session API (custom registry)

When blueprints are registered to a custom `*Registry` instead of the global one:

```go
reg := seedling.NewRegistry()
seedling.MustRegisterTo(reg, userBlueprint)

session := seedling.NewSession[User](reg)
result := session.InsertOne(t, db)
```

For pgx with a session-scoped transaction:

```go
session := seedlingpgx.NewTestSession[User](t, reg, pool, pgx.TxOptions{})
result := session.InsertOne(t, session.DB())
```

## Debugging

```go
result := seedling.InsertOne[Task](t, db)
t.Log(result.DebugString()) // prints the insertion tree

// Log FK assignments during execution
seedling.InsertOne[Task](t, db,
    seedling.WithInsertLog(func(log seedling.InsertLog) {
        t.Logf("step %d: %s (table=%s)", log.Step, log.Blueprint, log.Table)
    }),
)
```

## Check every fixture against the database

```go
func TestFixtures(t *testing.T) {
    seedling.CheckRegistry(t, reg, func(t *testing.T) seedling.DBTX {
        return seedling.WithTx(t, db)
    }, seedling.CheckRepeat(2))
}
```

Inserts every blueprint with its defaults and each trait as subtests (`user/default`, `user/admin`), reporting the blueprint, trait, and relation path of a failing insert. Add `CheckTraits` for combinations, `ExpectFailure` for traits meant to fail, and `SkipBlueprint` / `SkipTrait` to leave cases out.

## Plan — inspect before inserting

```go
plan := seedling.Build[Task](t)
t.Log(plan.DebugString())   // planned tree
t.Log(plan.DryRunString())  // INSERT order and FK assignments

result := plan.Insert(t, db) // execute the plan
```

## Notes

- Prefer a test-local registry (a `NewRegistry()` built from the generated `NewBlueprints().MustRegister(reg)`, or `seedling.NewRegistry()` + `MustRegisterTo`) with `seedling.NewSession[T](reg)` over the global registry and package-level helpers; a per-test registry keeps blueprint state isolated between tests and packages.
- `InsertOne` / `InsertMany` accept a `testing.TB` and fail the test on error. Use the `E` variants (`InsertOneE`, `InsertManyE`) in non-test contexts or when you need explicit error handling.
- Prefer transaction rollback over `Cleanup` for test isolation — it is faster and guarantees no leftover data.
