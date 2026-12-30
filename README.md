<p align="center">
  <img src="assets/logo.png" width="256" height="256" alt="seedling logo">
</p>

<h1 align="center">seedling</h1>

<p align="center">
  <strong>Dependency-aware test data builder for Go and SQL databases.</strong><br>
  seedling lets tests create only the rows they need while automatically resolving foreign-key dependencies in the correct order. You provide the insert logic. seedling handles planning, FK assignment, and execution order.
</p>

<p align="center">
  <a href="https://pkg.go.dev/github.com/mhiro2/seedling">
    <img src="https://pkg.go.dev/badge/github.com/mhiro2/seedling.svg" alt="Go Reference">
  </a>
  <a href="https://deepwiki.com/mhiro2/seedling"><img src="https://img.shields.io/badge/DeepWiki-mhiro2%2Fseedling-blue.svg?logo=data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAACwAAAAyCAYAAAAnWDnqAAAAAXNSR0IArs4c6QAAA05JREFUaEPtmUtyEzEQhtWTQyQLHNak2AB7ZnyXZMEjXMGeK/AIi+QuHrMnbChYY7MIh8g01fJoopFb0uhhEqqcbWTp06/uv1saEDv4O3n3dV60RfP947Mm9/SQc0ICFQgzfc4CYZoTPAswgSJCCUJUnAAoRHOAUOcATwbmVLWdGoH//PB8mnKqScAhsD0kYP3j/Yt5LPQe2KvcXmGvRHcDnpxfL2zOYJ1mFwrryWTz0advv1Ut4CJgf5uhDuDj5eUcAUoahrdY/56ebRWeraTjMt/00Sh3UDtjgHtQNHwcRGOC98BJEAEymycmYcWwOprTgcB6VZ5JK5TAJ+fXGLBm3FDAmn6oPPjR4rKCAoJCal2eAiQp2x0vxTPB3ALO2CRkwmDy5WohzBDwSEFKRwPbknEggCPB/imwrycgxX2NzoMCHhPkDwqYMr9tRcP5qNrMZHkVnOjRMWwLCcr8ohBVb1OMjxLwGCvjTikrsBOiA6fNyCrm8V1rP93iVPpwaE+gO0SsWmPiXB+jikdf6SizrT5qKasx5j8ABbHpFTx+vFXp9EnYQmLx02h1QTTrl6eDqxLnGjporxl3NL3agEvXdT0WmEost648sQOYAeJS9Q7bfUVoMGnjo4AZdUMQku50McDcMWcBPvr0SzbTAFDfvJqwLzgxwATnCgnp4wDl6Aa+Ax283gghmj+vj7feE2KBBRMW3FzOpLOADl0Isb5587h/U4gGvkt5v60Z1VLG8BhYjbzRwyQZemwAd6cCR5/XFWLYZRIMpX39AR0tjaGGiGzLVyhse5C9RKC6ai42ppWPKiBagOvaYk8lO7DajerabOZP46Lby5wKjw1HCRx7p9sVMOWGzb/vA1hwiWc6jm3MvQDTogQkiqIhJV0nBQBTU+3okKCFDy9WwferkHjtxib7t3xIUQtHxnIwtx4mpg26/HfwVNVDb4oI9RHmx5WGelRVlrtiw43zboCLaxv46AZeB3IlTkwouebTr1y2NjSpHz68WNFjHvupy3q8TFn3Hos2IAk4Ju5dCo8B3wP7VPr/FGaKiG+T+v+TQqIrOqMTL1VdWV1DdmcbO8KXBz6esmYWYKPwDL5b5FA1a0hwapHiom0r/cKaoqr+27/XcrS5UwSMbQAAAABJRU5ErkJggg==" alt="DeepWiki"></a>
  <a href="../../releases"><img alt="Release" src="https://img.shields.io/github/v/release/mhiro2/seedling"></a>
  <a href="https://github.com/mhiro2/seedling/actions/workflows/ci.yaml">
    <img src="https://github.com/mhiro2/seedling/actions/workflows/ci.yaml/badge.svg?branch=main" alt="CI">
  </a>
  <img src="https://img.shields.io/badge/license-MIT-green?style=flat-square" alt="MIT License">
</p>

---

## ✨ Why seedling?

Manually wiring FK dependencies across 4 tables:

```go
func TestCreateTask(t *testing.T) {
    company, err := db.InsertCompany(ctx, InsertCompanyParams{Name: "acme"})
    if err != nil { t.Fatal(err) }

    user, err := db.InsertUser(ctx, InsertUserParams{
        Name: "alice", CompanyID: company.ID,
    })
    if err != nil { t.Fatal(err) }

    project, err := db.InsertProject(ctx, InsertProjectParams{
        Name: "renewal", CompanyID: company.ID,
    })
    if err != nil { t.Fatal(err) }

    task, err := db.InsertTask(ctx, InsertTaskParams{
        Title: "design", ProjectID: project.ID, AssigneeUserID: user.ID,
    })
    if err != nil { t.Fatal(err) }

    _ = task
}
```

With seedling, the graph is resolved automatically:

```go
func TestCreateTask(t *testing.T) {
    result := seedling.InsertOne[Task](t, db)
    task := result.Root()
    _ = task
}
```

seedling handles FK ordering, graph expansion, and cleanup so your tests stay focused on what matters:

- 🪶 Zero runtime dependencies in the core module; optional DB helpers live in companion packages
- 🔗 Automatic FK resolution with topological insert ordering and minimal graph expansion
- 🌿 First-class relation kinds: `BelongsTo`, `HasMany`, `ManyToMany`, plus composite keys and explicit FK conversion into `sql.NullInt64`, `pgtype.Int8`, or named ID types
- 🔧 Per-test overrides via `Set`, `Use`, and `Ref`, including the count and per-record options of `HasMany` / `ManyToMany` children
- 🧱 Generated typed builders (`f.Task().Title("review").Assignee(f.User().Name("alice"))`) that turn field and relation mistakes into compile errors
- ⚡ Optional `InsertBatch` / `DeleteBatch` callbacks that write and clean up each dependency wave of a plan in one call, so `InsertMany` of 1,000 records costs a few round trips instead of 1,000, or a single one with preset keys and a deferring handle such as `seedlingpgx.Pipeline` ([Fast Test Suites](./docs/guide.md#fast-test-suites))
- ♻️ `WithTx` for auto-rollback transactions that keep `t.Parallel()` tests isolated, `AutoCleanup` to delete a test's committed rows when it ends, or `Shared` for read-only reference data inserted once per package
- 🧪 `CheckRegistry` inserts every blueprint and trait against the real database, so a migration that breaks a fixture fails in one place
- 🔌 Works with sqlc, `database/sql`, pgx, GORM, ent, or any other DB handle you own
- 🔢 A per-test generation `Scope` passed to `Defaults`: named sequences, unique values, seeded randomness, and a fixed clock shared by every insert in the test
- 🎲 Deterministic fake data via [`seedling/faker`](https://pkg.go.dev/github.com/mhiro2/seedling/faker) with multi-locale support (en, ja, zh, ko, de, fr)

For advanced features such as `InsertMany`, batch sharing, explicit sharing across relation paths with `Scenario`, `Only`, `When`, and dry runs, see the [Guide](./docs/guide.md).

## 📦 Installation

Install the core module:

```bash
go get github.com/mhiro2/seedling@latest
```

Then add an import in your code:

```go
import "github.com/mhiro2/seedling"
```

[`seedling/faker`](https://pkg.go.dev/github.com/mhiro2/seedling/faker) is included in the core module. The pgx companion is published as a separate Go module and must be installed separately:

```bash
go get github.com/mhiro2/seedling/seedlingpgx@latest
```

Install the `seedling-gen` CLI (pick one):

```bash
# Homebrew (macOS / Linux) — [third-party tap](https://github.com/mhiro2/homebrew-tap)
brew install --cask mhiro2/tap/seedling-gen
```

```bash
# Go toolchain
go install github.com/mhiro2/seedling/cmd/seedling-gen@latest
```

## 🚀 Quick Start

The shortest path is two steps: generate blueprints from your schema, then call `InsertOne` in a test.

1. **Generate blueprints from your schema**

   ```bash
   # From SQL DDL
   seedling-gen sql --pkg testutil --out blueprints_gen.go schema.sql
   ```

   Other input sources are supported (sqlc, GORM, ent, Atlas) -- see the [Guide](./docs/guide.md#cli) for the full list. A migration directory works too: `ALTER` / `DROP` / `RENAME` statements are applied in order, and a change the parser cannot follow is reported with its file and line ([details](./docs/guide.md#migrations-and-the-current-schema)).

   This generates struct types and a `Blueprints` struct (built by `NewBlueprints()`) holding one blueprint per table, with constraint-aware `Defaults` for common scalar fields (unique columns draw from the test's scope, enums take an allowed value, lengths are respected), relations, `Register` / `MustRegister` methods, and typed builders returned by `NewFixtures(reg)`. The file is rewritten on every run, so keep your DB logic in a separate hand-written file of the same package:

   ```go
   // blueprints.go (hand-written)
   func NewRegistry() *seedling.Registry {
       blueprints := NewBlueprints()
       blueprints.Company.Insert = func(ctx context.Context, db seedling.DBTX, v Company) (Company, error) {
           return insertCompany(ctx, db, v) // your DB call
       }
       blueprints.User.Insert = func(ctx context.Context, db seedling.DBTX, v User) (User, error) {
           return insertUser(ctx, db, v) // your DB call
       }

       reg := seedling.NewRegistry()
       blueprints.MustRegister(reg)
       return reg
   }
   ```

   Plain DDL does not say how rows are written, so `sql` and `atlas` leave `Insert` unset and registration fails until you set it. The sqlc, GORM, and ent adapters generate `Insert` where they can. Re-run the same command after a schema change; your hand-written file needs no repair, and adding `--check` in CI fails when the generated file is stale.

   Generated relations retain the referenced columns, so foreign keys targeting unique non-primary columns use `RefField`/`RefFields` instead of being treated as primary-key references. Relations are still named after the referenced table, so recording those columns does not rename an existing relation; a name derived from the FK columns is used only to separate two foreign keys that would otherwise collide. A nullable FK that sqlc or GORM types as `sql.NullInt64`, `sql.Null[T]`, `pgtype.Int8`, or a similar wrapper gets a generated `Convert` entry, so the parent key is stored with `Valid: true`. Generated `Defaults` follow single-column constraints from the schema — `UNIQUE` columns get `scope.Unique(...)` / `scope.UniqueN(...)` / `scope.Seq(...)` values that stay distinct across every insert of a test, enum and `CHECK (col IN (...))` columns take an allowed value, `VARCHAR(n)` values fit, and `UUID` / `JSON` columns get valid values — and skip primary keys, relation FK fields, and unsupported custom types. They make inserts usable with zero setup, not a solver for composite or business constraints.

   The snippets below assume the generated package is named `testutil`.
   For a runnable minimal version of this flow, see [examples/quickstart](./examples/quickstart).

2. **Use it in tests**

   ```go
   func TestUser(t *testing.T) {
       reg := testutil.NewRegistry()

       result := seedling.NewSession[testutil.User](reg).InsertOne(t, db)
       user := result.Root()

       if user.ID == 0 {
           t.Fatal("expected user ID to be set")
       }
       if user.CompanyID == 0 {
           t.Fatal("expected company to be inserted automatically")
       }
   }
   ```

   The generated typed builders do the same with compile-time checks on fields and relations:

   ```go
   f := testutil.NewFixtures(reg)
   user := f.User().Name("alice").Company(f.Company().Name("acme")).Insert(t, db).Root()
   ```

That is the entire happy path. The next section shows the handful of patterns you reach for once tests grow.

## 🧩 Typical Use Cases

These three patterns cover the majority of real test code. Anything beyond them lives in the [Guide](./docs/guide.md).

> [!NOTE]
> All snippets below assume the generated package (e.g. from `seedling-gen sql --pkg testutil schema.sql`) is imported as `testutil`, and `reg := testutil.NewRegistry()` (the hand-written function above) has been called. The package name is set by `--pkg`; rename to whatever fits your project.

### Override a field

Use `Set` when a test needs a specific column value:

```go
result := seedling.NewSession[testutil.User](reg).InsertOne(t, db,
    seedling.Set("Name", "alice"),
)
user := result.Root()
_ = user
```

### Reuse an existing parent row

Use `Use` to bind a relation to a row you already inserted, instead of letting seedling create another one:

```go
company := seedling.NewSession[testutil.Company](reg).InsertOne(t, db).Root()

result := seedling.NewSession[testutil.User](reg).InsertOne(t, db,
    seedling.Use("company", company),
)
user := result.Root()
_ = user
```

### Auto-rollback per test, in parallel

Wrap each test in a transaction that rolls back automatically on cleanup: no manual deletion, and no state leaking across tests, so they can run at the same time. A suite spends most of its time waiting for the database, which makes `t.Parallel()` the largest speedup for tests with small fixtures.

```go
func TestUser(t *testing.T) {
    t.Parallel()
    tx := seedling.WithTx(t, db) // rollback runs at t.Cleanup
    user := seedling.NewSession[testutil.User](reg).InsertOne(t, tx).Root()
    _ = user
}
```

For a runnable example, see [examples/with-tx](./examples/with-tx). For pgx-based projects, [`seedlingpgx.WithTx`](https://pkg.go.dev/github.com/mhiro2/seedling/seedlingpgx#WithTx) provides the same workflow, and with sqlc and UUID keys, blueprints generated with `seedling-gen sqlc --pgx-batch --preset-uuid-keys` insert a whole graph in one round trip once pgx has prepared the statements:

```go
func TestUser(t *testing.T) {
    t.Parallel()
    db := seedlingpgx.WithPipeline(t, pool) // BEGIN travels with the first insert
    user := seedling.NewSession[testutil.User](reg).InsertOne(t, db).Root()
    _ = user
}
```

See [Fast Test Suites](./docs/guide.md#fast-test-suites) for choosing among these options.

## 🩺 Diagnostics

When a graph misbehaves, you usually want to answer one of three questions: _what would be inserted_, _what was inserted_, or _how do I clean it up_. seedling exposes one helper for each.

### Inspect the plan before executing

Use `Build` to construct the plan without inserting, then print the dependency tree or the dry-run insert order:

```go
plan := seedling.NewSession[testutil.Task](reg).Build(t,
    seedling.Ref("project", seedling.Set("Name", "renewal")),
)

t.Log(plan.DebugString())   // dependency tree
t.Log(plan.DryRunString())  // insert order + FK assignments

result := plan.Insert(t, db)
_ = result
```

`plan.Snapshot()` returns the same plan as data — each record's table, relation path, and why it was planned, plus per-table insert counts — so a test can assert that a fixture still creates the records it should. `seedling.MaxNodes(n)` stops planning once a graph would exceed `n` records; `BuildMany` plans a batch the way `InsertMany` inserts it. See [Plan snapshots and node limits](./docs/guide.md#plan-snapshots-and-node-limits).

### Trace inserts at runtime

`WithInsertLog` reports each insert step (table, primary key, FK assignments) as it happens:

```go
result := seedling.NewSession[testutil.Task](reg).InsertOne(t, db,
    seedling.WithInsertLog(func(log seedling.InsertLog) {
        t.Logf("step %d: %s (fks: %v)", log.Step, log.Table, log.FKBindings)
    }),
)
_ = result
```

### Clean up when transactions are not an option

If you cannot use `WithTx` — for example, an HTTP server under test reads the database over its own connection — call `AutoCleanup` once. Every insert of the test is recorded, including one that fails partway, and deleted in reverse order when the test ends:

```go
seedling.AutoCleanup(t, db)
user := seedling.NewSession[testutil.User](reg).InsertOne(t, db).Root()
_ = user
```

To clean up a single result yourself, call `Result.Cleanup`:

```go
result := seedling.NewSession[testutil.User](reg).InsertOne(t, db)
t.Cleanup(func() { result.Cleanup(t, db) })
```

`Cleanup` uses a bounded context that remains active during `t.Cleanup`, even after the test context is canceled. Its budget follows the test binary's own deadline; pass `seedling.WithCleanupTimeout` to cap it explicitly when tearing down a large graph against a slow database.

Every blueprint in the inserted graph (the root and every auto-inserted parent) needs a `Delete` callback. All callbacks are checked up front, so if any is missing `Cleanup` fails with `ErrDeleteNotDefined` before deleting anything, and an insert under `AutoCleanup` fails before inserting anything. `seedling-gen` emits `Delete` for `gorm` and `ent`, and for `sqlc` when a unique `Delete<Table>` query exists; the `sql` and `atlas` subcommands leave it for you to write.

### Check every fixture after a migration

`CheckRegistry` runs every blueprint with its defaults and with each trait through your `Insert` callbacks, one subtest per case, and reports the blueprint, trait, and relation path of anything that fails:

```go
func TestFixtures(t *testing.T) {
    seedling.CheckRegistry(t, reg, func(t *testing.T) seedling.DBTX { return seedling.WithTx(t, db) })
}
```

See [Checking every blueprint against the database](./docs/guide.md#checking-every-blueprint-against-the-database) for trait combinations, repeated inserts, and expected failures.

The [Guide](./docs/guide.md#debugging-and-cleanup) lists the full set of debugging APIs, including `BatchResult.NodeAt` for `InsertMany` graphs.

## ⚖️ Comparison

| Tool | Main model | Strong at | Not designed for |
| --- | --- | --- | --- |
| seedling | Dependency-aware builders with DB callbacks | Per-test graph generation, automatic FK resolution, type-safe overrides, graph inspection, codegen | Bulk loading large static fixture files |
| [eyo-chen/gofacto](https://github.com/eyo-chen/gofacto) | Generic factory with explicit FK associations | Ergonomic zero-config field filling, `WithOne`/`WithMany` associations, multi-DB support | Automatic graph resolution, minimal graph expansion |
| [go-testfixtures/testfixtures](https://github.com/go-testfixtures/testfixtures) | Fixture files loaded into DB | Stable predefined datasets for integration tests | Relation-aware per-test graph construction |
| [bluele/factory-go](https://github.com/bluele/factory-go) | In-memory object factories | Flexible object construction and traits-like composition | Planning SQL insert order across FK graphs |
| [brianvoe/gofakeit](https://github.com/brianvoe/gofakeit) | Fake data generator | Realistic random values | Database insertion orchestration or relation expansion |

## 📂 Examples

- [basic](./examples/basic): register blueprints and insert rows with automatic parent creation
- [quickstart](./examples/quickstart): seedling-gen output kept apart from a hand-written `NewRegistry()`, matching the README Quick Start
- [custom-defaults](./examples/custom-defaults): customize values with `Set`, `With`, and `Generate`
- [reuse-parent](./examples/reuse-parent): reuse existing rows with `Use`
- [batch-insert](./examples/batch-insert): batch inserts with shared `Ref` dependencies and per-row `SeqRef` overrides
- [with-tx](./examples/with-tx): `database/sql` transaction helper with `seedling.WithTx`
- [sqlc](./examples/sqlc): wire blueprints to sqlc-generated query code
- pgx transactions and pipelined batches: use `github.com/mhiro2/seedling/seedlingpgx` with `pgxpool.Pool` or `*pgx.Conn`
- GORM / ent / Atlas: use the `seedling-gen gorm`, `seedling-gen ent`, or `seedling-gen atlas` subcommands to generate blueprints from your existing schema definitions. Run entc first: the Ent adapter verifies exact field and builder signatures against the generated package supplied with `--import-path`

## 📚 Learn More

- [Guide](./docs/guide.md) -- workflows, full option reference (`Only`, `When`, `InsertMany`, batch sharing, ...), and integration patterns
- [Architecture](./ARCHITECTURE.md) -- internal pipeline design (planner, graph, executor)
- [Agent Skill: seedling-gen CLI](./skills/seedling-gen-cli/SKILL.md) -- instructions for AI agents that need to choose the right generator mode and scaffold blueprints
- [Agent Skill: seedling test setup](./skills/seedling-test-setup/SKILL.md) -- instructions for AI agents that write Go tests using seedling blueprints
- [pkg.go.dev API reference](https://pkg.go.dev/github.com/mhiro2/seedling) -- full type and function docs

## 🛠️ Development

`make fmt` and `make lint` cover the root, `integration`, and `seedlingpgx` modules; `make test` runs the root and `seedlingpgx` unit tests. The integration suites run separately with `make test-integration-{postgres,mysql,sqlite}`. PostgreSQL and MySQL start containers with testcontainers and skip when Docker is unavailable; set `SEEDLING_INTEGRATION_REQUIRED=1` (as CI does) to turn that skip into a failure. SQLite runs in-process and never skips. Fuzz targets run weekly in CI and on demand with `make fuzz`. `make bench-postgres` compares the round trips and time of inserting fixtures one record at a time, through `seedlingpgx` batch callbacks, and through a `seedlingpgx.Pipeline` against a PostgreSQL container.

Releases are built from `vX.Y.Z` tags, and `seedlingpgx/vX.Y.Z` is tagged on the same commit. Because `seedlingpgx` is a separate module, it pins the `seedling` version its consumers resolve, while a `replace` directive builds it against the in-repo root during development. Before tagging, set that pin to the release being cut; `make check-seedlingpgx-parent-version VERSION=vX.Y.Z` verifies it.

## 📝 License

MIT
