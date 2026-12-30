# seedling architecture

Internal design documentation explaining how seedling turns a root model plus options into inserted records. For practical usage, see the [Guide](./docs/guide.md).

## Overview

```mermaid
flowchart LR
    A["Public API<br/>InsertOne / Build / InsertMany"] --> B["Option collection<br/>Set / Use / Ref / Omit / When / With"]
    B --> C["planner.Plan<br/>expand relations and validate options"]
    C --> D["graph.Graph<br/>nodes + dependency edges + FK/PK bindings"]
    D --> E["graph.Waves<br/>dependency waves in execution order"]
    E --> F["executor.Execute<br/>assign FKs and call Blueprint.Insert"]
    F --> G["Result<br/>Root + Nodes + Graph"]
```

At a high level:

- `planner` decides which records must exist.
- `graph` stores those records and the PK-to-FK bindings between them.
- `executor` walks the graph in topological order, assigns FK fields, and runs inserts.

## Pipeline

### 1. Public API boundary

`BuildE[T]` resolves the root blueprint, collects options, and delegates graph construction to `internal/planner`.

Root options go through one resolution pass shared by `BuildE`, `InsertOneE`, and `InsertManyE`. Each option resolves itself into the option set of its node in written order: traits expand in place, `Ref` options resolve into the child option set of their relation against that relation's blueprint, and for `InsertMany` each record's `Seq`, `SeqRef`, and `SeqUse` become the `Set`, `Ref`, and `Use` they produce. Placement rules are checked as each option resolves — root-only options (`WithContext`, `AfterInsert`, `WithInsertLog`, `InScope`, `Only`) are rejected under `Ref`, sequence options outside `InsertMany`, and after-insert callbacks for another type — so an option behaves the same whether it is written directly or inside a trait. Options under the `Ref` of a `has_many` or `many_to_many` relation are collected first and resolved once per related record after the whole tree is known, because `Count`, `Use`, and the options of each element can come from any `Ref` or trait in the tree. Each element resolves with its index, so `At` and `Each` select their records and `Through` resolves into that element's join-record options. The resolved tree is then converted to the planner's option sets, which carry only plain node options plus one entry per collection element.

`Scenario` resolves the options of each added record the same way and hands the planner one root per record through `planner.PlanRoots`. Roots are planned in the order they were added, each with its own node namespace and no implicit sharing. A `Link` resolves to the index of an earlier root, and the expander binds that relation to the earlier root's node instead of expanding a parent; because a link can only point backwards, the combined graph stays acyclic. The graph has no single root, so results map each `Node[T]` handle to its root node ID.

Planning runs in a `Scope`, the generation environment that `Defaults` receive: named sequences, a seeded source of independent random generators, a fixed clock, and a namespace. The public API picks the scope before planning — an `InScope` option, then one bound to the `Session` or `Scenario`, then `TestScope(tb)` for the testing APIs, and finally a process-wide scope — and hands it to the registry adapter, which closes each blueprint's `Defaults` over it and offers its `Rand` as the source for `Generate` options without `WithRand`. The planner itself stays scope-agnostic and only calls the closures. Because `Defaults` and `Generate` run during planning, a plan carries the values it drew; re-executing a plan reuses them instead of drawing again. `TestScope` keys scopes by `testing.TB` and drops them in `tb.Cleanup`, deriving the namespace and seed from `tb.Name()` so one test's draws repeat across runs.

`Plan[T]` is intentionally reusable:

- `BuildE` creates the graph once.
- `InsertE` clones that graph before execution. `InsertManyE` clones its batch graph too, so every node owns the values it was built from.
- `AfterInsert` callbacks run after executor completion.
- `AfterInsert` closures are captured once at build time, so reusing a plan also reuses any callback state they hold.

### 2. Planner

The planner starts from the root blueprint and recursively expands required relations.

Inputs:

- root Go type
- registry-backed blueprint definitions
- normalized option set

Outputs:

- `graph.Graph`
- fully expanded nodes for the requested fixture
- dependency edges annotated with referenced-field/FK bindings (primary keys by default)

Core responsibilities:

- validate `Use`, `Ref`, `Omit`, `When`, and FK-related `Set`
- create a node from `Defaults`, which the public API has already bound to the plan's `Scope`
- apply root and nested options before execution; `Set` options apply in the order written
- expand `belongs_to`, `has_many`, and `many_to_many`
- lazy evaluation with `Only(...)`: skip root-level relations not in the set, building only the required subgraph
- reuse already-expanded nodes by node ID
- detect cycles during expansion: a required relation that returns to a blueprint already on the expansion stack with the same options and the same back-reference-bound relations has no finite expansion and is rejected with `ErrCycleDetected` (model self/mutual references as `Optional`). A `has_many` child whose `belongs_to` is bound to the parent that created it does not count as a revisit, so `employee -> department -> employees` expands finitely. A `Use` or `Ref` on such a bound relation is rejected, since honoring it would replace or rebuild the parent that already exists
- mark `Use(...)` relations as provided nodes so the executor skips insertion
- bind `Link(...)` relations to the node of an earlier `Scenario` root, which is inserted once and shared
- record on every node the relation that created it, and enforce `MaxNodes` as each node is added rather than after the whole graph is built

Relation expansion rules:

- `belongs_to`: expand the parent first and add an edge `parent -> child`
- `has_many`: create child nodes and bind each child back to the parent
- `many_to_many`: create the related child node plus an explicit join node; an element provided through `Use` becomes a provided node, so only its join node is inserted
- a collection relation configured per element creates one child per element; otherwise it creates `Count` children from defaults

```mermaid
flowchart TD
    T["task"] -->|belongs_to project_id <- projects.id| P["project"]
    T -->|belongs_to assignee_user_id <- users.id| U["user"]
    P -->|belongs_to company_id <- companies.id| C1["company"]
    U -->|belongs_to company_id <- companies.id| C2["company"]
```

The planner graph is dependency-oriented, so a child keeps edges to the parents it depends on.

### 3. Graph

`internal/graph` is the neutral representation between planning and execution.

Each node stores:

- blueprint name
- table name
- current value
- primary key fields
- whether the node is provided by the caller
- its origin: the node and relation that planned it, with the element index for collections, from which `Path()` derives a readable relation path such as `task.project.company`

The public `PlanSnapshot` is built from these fields in topological order, and executor insert failures carry the same path, so diagnostics never expose the opaque node IDs as the only locator.

Each edge stores one or more field bindings:

- referenced parent field (a primary key field by default)
- child FK field
- an optional converter from `Relation.Convert`, for an FK field that stores the key in another type (`sql.NullInt64`, `pgtype.Int8`, a named ID type)

This is what lets seedling support composite keys without special executor branches.

The graph must be acyclic. `Waves()` runs Kahn's algorithm one frontier at a time and returns the nodes in dependency waves: the first wave holds the nodes with no dependencies, and each later wave the nodes whose dependencies all sit in earlier waves, so no node depends on another of its wave. Within a wave, the nodes of one blueprint are adjacent and keep the order they were planned in, and blueprints follow the order their first node was planned, so the roots of an `InsertMany` batch and the children of a `has_many` relation are inserted in index order, and auto-increment keys and timestamps follow it. `TopoSort()` concatenates the waves; snapshots, dry runs, validation, and cleanup all read this one order. `Clone()` keeps that order and the order of every node's edges, so each execution of a `Plan` inserts and binds foreign keys exactly as the first did.

### 4. Executor

The executor consumes a cloned graph and mutates node values during execution. Before the first insert, it resolves every blueprint and validates node types plus all FK bindings. Referenced parent fields are checked by declared type only, because a parent's `Insert` may still allocate the embedded struct that holds them; the child's own FK field is checked against its value, since nothing populates that between the check and the assignment. This preflight keeps graph-shape errors from appearing after rows have already been created.

After preflight, the executor walks the waves. Each wave is split into runs of adjacent nodes of one blueprint, and every node of a run goes through these steps:

1. Read referenced values from dependency parents, all of which earlier waves inserted.
2. Assign those values into the child FK fields.
3. Skip insert when the node is provided via `Use(...)`.
4. Otherwise insert it: a blueprint with `InsertBatch` receives every node of the run to insert in one `InsertBatch(ctx, db, values)` call (unless the run inserts a single node, the blueprint also has `Insert`, and the handle is not a `Flusher`); any other blueprint gets one `Insert(ctx, db, value)` call per node.
5. Store the inserted value back on the node and in the result map, and keep a copy for cleanup so later inserts cannot change which row `Delete` receives.

Batching by wave is what turns an `InsertMany` of n records from n round trips into one call per blueprint and dependency level. An `InsertBatch` result must have one value per input, in input order, each passing the same nil and type checks as an `Insert` result; a failed call completes none of its nodes, and its `InsertFailedError` carries the relation path of every node it was given.

When the database handle implements `Flusher`, the executor calls `Flush` once after the last callback, also after a failed one, so callbacks may queue their statements on the handle instead of running them. A parent's key reaches its children only through the value its callback returned, so a callback that queues its statement must return a record whose keys were already set, such as a UUID drawn in `Defaults`; with such records the whole plan is sent in one round trip. A failed flush fails the execution and keeps no node in the result: which statements were written is unknown, and deleting a record whose insert failed could remove a row that already held its preset key. A handle that sends queued statements early must therefore report a failed early send from its next `Flush`. Cleanup flushes the same way and marks its nodes deleted only after the flush succeeded; a `CleanupTracker` queues the deletes of every recorded insert before its single flush.

```mermaid
sequenceDiagram
    participant API as Plan.InsertE
    participant G as graph.Graph
    participant X as executor.Execute
    participant DB as Blueprint.Insert / InsertBatch

    API->>G: Clone()
    API->>X: Execute(ctx, db, cloned graph)
    X->>G: Waves()
    X->>X: preflight blueprints, node types, and FK bindings
    loop for each wave, for each run of one blueprint
        X->>X: assign referenced parent fields to child FKs
        alt blueprint has InsertBatch
            X->>DB: InsertBatch(ctx, db, values of the run)
            DB-->>X: inserted values with PKs, in order
        else
            X->>DB: Insert(ctx, db, value), once per node
            DB-->>X: inserted value with PKs
        end
    end
    X-->>API: Result{Root, Nodes, Graph}
```

Important detail:

- FK fields are not finalized by the planner.
- They are assigned by the executor immediately before each insert.
- This allows database-generated primary keys, or other returned referenced values, to flow into downstream child nodes.
- If execution stops after some inserts succeed, the executor returns those nodes with the error. Its partial graph contains only completed nodes, so `Result.CleanupE` and `BatchResult.CleanupE` never attempt to delete failed or unvisited nodes. That graph keeps the original root when the root completed and has no root otherwise, so `DebugString` never presents an arbitrary surviving node as the root.
- Binding a pointer key into a nullable `*T` FK allocates storage for the child, so a child's `Insert` writing through its FK cannot rewrite the parent's key.
- A binding with a converter is checked by both of the converter's types during preflight: the parent field must be assignable to its input, and its output to the FK field. The converter itself runs on the value the parent's `Insert` returned, so it never sees a key the database has not assigned yet. Converting is opt-in per field; there is no implicit conversion between named and underlying types.
- Cleanup walks the waves last to first and requires a `Delete` or `DeleteBatch` callback on every non-provided blueprint. It validates all callbacks before issuing the first delete, so a missing one surfaces as `ErrDeleteNotDefined` with no rows removed rather than as a half-finished teardown. Within a wave, the records of a blueprint with `DeleteBatch` go to one call; a failed call marks none of them deleted, so a resumed cleanup retries the whole call.
- A `CleanupTracker` (from `AutoCleanup` or `WithCleanup`) sits at the public API boundary rather than in the executor. Before `Execute` it checks that every non-provided node's blueprint has `Delete`, so nothing is inserted that it could not remove; right after `Execute` returns, and before a testing wrapper can call `Fatal`, it keeps the same partial graph, delete callbacks, and as-inserted values a `Result` would clean up with. At test end it replays those entries newest first, which keeps records that `Use` an earlier insert ahead of the records they point at. Testing APIs find the tracker by test name, walking up subtest names, the same way they find their `Scope` by test.

### Shared fixtures

`Shared[T]` wraps one `InsertOneE` behind a mutex: the first `Get` runs it with a private `CleanupTracker` bound through `Session.WithCleanup`, so the tracker checks every blueprint for a delete callback before inserting and records even a partial insert. The result's root, or the error, is kept; later calls return `clone.Value` of the root, so no caller can change another's copy. `Close` replays the tracker, which is the same children-first, wave-by-wave cleanup a `Result` runs, and marks the fixture closed. Because the tracker is bound explicitly, the testing APIs' `AutoCleanup` lookup never sees the shared rows.

### Registry check

`CheckRegistry` reads the registered blueprints and runs one case per blueprint default, trait, and requested trait combination as nested subtests. Each case resolves the trait through `BlueprintTrait` and goes through the same non-generic plan builder and `Plan.InsertE` path the typed APIs use (with `any` as the value type), so it exercises the user's real `Insert` callbacks, the subtest's `Scope`, and any `AutoCleanup` tracker exactly as a test would. Failures carry the relation path from the executor's `InsertFailedError`, which is what lets a broken grandparent be located without reading node IDs.

## Why the split exists

This separation keeps the core predictable:

- `planner` is about shape and validity.
- `graph` is about transport and ordering.
- `executor` is about runtime values and side effects.

That split also enables `DebugString()`, `DryRunString()`, `Validate()`, graph cloning, and future graph export features without entangling insertion logic.

## seedling-gen code generation pipeline

`seedling-gen` generates blueprint registration code from various schema sources. Install it with Homebrew (`brew install --cask mhiro2/tap/seedling-gen`) or `go install github.com/mhiro2/seedling/cmd/seedling-gen@latest` (see [README Installation](./README.md#-installation)). Adapters parse their inputs independently, then normalize the results into a shared intermediate representation before rendering.

```mermaid
flowchart LR
    SQL["sql subcommand<br/>schema.sql"] --> Parse["ParseSchema"]
    SQLCConfig["sqlc --config<br/>sqlc.yaml"] --> ParseC["ParseSqlcConfig<br/>+ ParseSchema"]
    SQLCManual["sqlc --dir + schema.sql<br/>generated Go + SQL DDL"] --> Parse
    SQLCManual --> ParseSqlc["ParseSqlcDir"]
    GORM["GORM models<br/>*.go with gorm tags"] --> ParseG["ParseGormDir<br/>go/ast"]
    ENT["ent schemas<br/>Fields() / Edges()"] --> ParseE["ParseEntSchemaDir<br/>go/ast"]
    ENTPKG["generated Ent package"] --> ResolveE["ResolveEntSchemas<br/>go/packages + go/types"]
    ATLAS["Atlas HCL<br/>schema.hcl"] --> ParseA["ParseAtlasHCL<br/>masked regex"]

    Parse --> T["[]Table"]
    ParseC --> T
    ParseA --> T

    ParseG --> GM["[]GormModel"]
    ParseE --> ResolveE
    ResolveE --> ES["[]EntSchema<br/>exact generated names"]
    ParseSqlc --> SQLC["SqlcInfo"]

    T --> IR["[]normalizedModel"]
    GM --> IR
    ES --> IR
    SQLC --> IR

    IR --> Render["shared blueprint renderer"]
    Render --> Out["generated Go file<br/>Blueprints + NewBlueprints"]
    Hand["hand-written file<br/>Insert / Traits / Defaults"] --> Reg["Blueprints.Register"]
    Out --> Reg
```

The SQL and Atlas parsers first build an offset-preserving masked copy of their input in which comments, string literals (with dialect-specific syntax such as PostgreSQL dollar quotes and nested comments, MySQL backslash escapes and `#` comments, and HCL heredocs), and quoted identifiers are neutralized. Structure is matched only in that copy, while names and types are read from the original at the same offsets, so text inside a string or comment can never become a table, column, or constraint.

The SQL parser splits each source file into statements at the semicolons left in the masked copy and applies them in order to a schema state, so a migration directory yields the tables its migrations produce. The state keeps each table's columns apart from its constraints, and records every constraint under the names a later statement may use, the declared one or the name PostgreSQL or MySQL would generate. `ALTER TABLE`, `DROP`, and `RENAME` statements edit that state; `Column` flags such as `IsPK`, `IsFK`, `Unique`, and the enum values a `CHECK` allows are derived from the constraints once every statement has been applied, so dropping a constraint also clears what it implied. Columns hold the enum type itself rather than its name, so a later `ALTER TYPE ... ADD VALUE` reaches them, a type created under a reused name does not, and `DROP TYPE ... CASCADE` drops them. A declared constraint name wins over a generated one when a statement drops or renames a constraint. Each source's rollback section (goose, sql-migrate, dbmate, tern) is cut at the first marker that is a comment in the masked copy, so the same text inside a string literal does not truncate the file, and a statement whose effect cannot be followed is reported with its file and line instead of being skipped, because a silently ignored `ALTER` would generate blueprints for a schema the database no longer has.

SQL DDL, sqlc config, manual sqlc mode, and Atlas HCL still share the common `[]Table` parser output, including both local and referenced FK columns and the single-column constraints that shape generated defaults: enum values (from `ENUM(...)`, `CREATE TYPE ... AS ENUM`, or `CHECK (col IN (...))`), maximum string lengths, and uniqueness (inline, table-level, or a single-column unique index). The parser reads only these fixed shapes rather than evaluating `CHECK` expressions, and a composite unique constraint marks no column unique. GORM and ent continue to parse into adapter-specific types (`[]GormModel`, `[]EntSchema`). Ent additionally loads the generated client package and binds schema fields to its exact entity, builder, and ID signatures; this preserves project-defined entc acronyms, incorporates generated mixin fields, and rejects missing or incompatible generated signatures. Before code generation, each adapter is normalized into the same `[]normalizedModel` IR, including PK metadata (inferred keys such as GORM's untagged `ID` are excluded from defaults like explicit ones), the embedded struct that promotes a field (so defaults for `gorm.Model` fields are nested under that struct's literal), explicit referenced-field mappings, belongs-to relations, and Insert/Delete hook bodies (GORM and ent always produce a Delete hook, sqlc only when a unique `Delete<Table>` query is present, and the DDL-only SQL/Atlas adapters produce none). With `--pgx-batch`, the sqlc adapter also reads the query constant, arguments, and scan targets from each matched query method's body and renders them as `seedlingpgx` batch callbacks; a body it cannot read is an error, so a batch never silently falls back to one record per round trip. `--preset-uuid-keys` further marks UUID keys the insert query accepts for `Defaults` to draw, and drops the scan of an insert that stores every column exactly as passed, which lets a `Pipeline` defer it. A shared pass then adds to every parent an optional `has_many` relation for each `belongs_to` that points at it, so the reverse side is available to tests without changing default graphs. For sqlc and GORM, another pass compares each `belongs_to` FK field type with the referenced field type and, when the FK is a known nullable wrapper of that type (`database/sql`, pgx v5 `pgtype`, or `github.com/google/uuid`), attaches a `Convert` entry. Package qualifiers are resolved through the imports of the file declaring each model rather than by name, so an aliased import still matches and an unrelated package named `sql` does not. Integer keys are converted only when the conversion is lossless, since a truncated key would silently reference another row. The final renderer is shared, so adapter-specific logic is isolated to parsing and normalization rather than duplicated template code.

Generated `Defaults` take the `*seedling.Scope` the record is planned in and derive each field's value from its type and constraints: unique columns draw `Scope.Unique` / `Scope.Seq`, enumerated columns take their first value, length-limited strings are cut to fit (unique ones through `Scope.UniqueN`), unique enums cycle through their values, UUID and JSON columns get valid values, and `time.Time` takes `Scope.Now()`. Because the scope rather than the generator supplies the varying part, regenerating never changes which values a test draws, and the generated file needs no `time` import for its defaults. The parameter name avoids every package name the file imports.

The renderer emits a single file marked `// Code generated by seedling-gen. DO NOT EDIT.` that owns only schema-derived content: model structs (SQL and Atlas), a `Blueprints` struct with one `seedling.Blueprint[T]` field per model, `NewBlueprints()`, and `Register` / `MustRegister` methods that join every registration error. Project-specific Insert/Delete callbacks, wrapped Defaults, Traits, and extra Relations live in a hand-written file of the same package that edits those fields before calling `Register`. Splitting ownership by file, rather than merging regenerated code into edited code, keeps regeneration a plain overwrite: adding a column or relation changes only the generated file, and the hand-written code keeps compiling because it addresses blueprints and fields by name. A model whose adapter cannot derive an Insert callback leaves it nil instead of emitting a stub, so `Register` fails loudly rather than reporting inserts that never reached the database. Imports are grouped as `goimports` does by default, and an adapter package whose name collides with another import (for example a sqlc package named `errors`) is rejected rather than rendered into code that cannot compile.

The same file declares `Fixtures` and one immutable typed builder per model, rendered from the normalized IR after the reverse relations are added. A builder holds the option list it accumulates and turns each typed method into the public option it stands for: field setters into `Set`, belongs-to methods into `Ref` / `Use` / `Link` taking the target model's builder, model type, or `Node`, and has-many methods into `Ref` with `Count` and one `At` per child builder. The runtime therefore stays type-erased while the generated surface rejects a wrong field, relation, or target model at compile time. Setters are emitted only for field types the generated file can name without guessing an import path; relation methods claim their names before fields, and a field whose name is already taken gets no setter.

`--check` reuses the same generation path, renders into memory, and compares the bytes with the `--out` file without writing, so CI can detect a schema change whose generated file was not refreshed.

The same normalization path also powers `seedling-gen --explain` and `--json`. Diagnostic mode emits both the parser output and the inferred blueprint summary, so relation naming, PK detection, and sqlc query matching can be inspected without reading generated code.

All parsers treat malformed input (unclosed parentheses, mismatched braces) as a hard error rather than returning partial results. When `-out` is specified, the output is written atomically via a temporary file so that a failure never leaves a partial file on disk.

## See Also

- [Guide](./docs/guide.md) -- practical workflows and API usage patterns
- [README](./README.md) -- project overview, Quick Start, and comparison table
- [pkg.go.dev API reference](https://pkg.go.dev/github.com/mhiro2/seedling) -- full type and function documentation
