//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/mhiro2/seedling"
	"github.com/mhiro2/seedling/integration/postgres/testutil"
	"github.com/mhiro2/seedling/seedlingpgx"
	"github.com/mhiro2/seedling/seedlingtest"
)

// pgxConn returns the native pgx connection behind one connection of the
// harness pool, released when the test ends.
func pgxConn(tb testing.TB, h *testutil.Harness) *pgx.Conn {
	tb.Helper()
	sc, err := h.DB.Conn(tb.Context())
	if err != nil {
		tb.Fatalf("acquire connection: %v", err)
	}
	tb.Cleanup(func() { _ = sc.Close() })
	var conn *pgx.Conn
	if err := sc.Raw(func(dc any) error {
		conn = dc.(*stdlib.Conn).Conn()
		return nil
	}); err != nil {
		tb.Fatalf("unwrap pgx connection: %v", err)
	}
	return conn
}

// pgxBatchRegistry registers company, user, project, and task blueprints that
// insert and delete through the seedlingpgx batch helpers only.
func pgxBatchRegistry() *seedling.Registry {
	reg := seedlingtest.NewRegistry()
	seedling.MustRegisterTo(reg, seedling.Blueprint[seedlingtest.Company]{
		Name: "company", Table: "companies", PKField: "ID",
		Defaults: func(*seedling.Scope) seedlingtest.Company { return seedlingtest.Company{Name: "acme"} },
		InsertBatch: seedlingpgx.InsertBatch(`INSERT INTO companies (name) VALUES ($1) RETURNING id`,
			func(v seedlingtest.Company) []any { return []any{v.Name} },
			func(row pgx.Row, v seedlingtest.Company) (seedlingtest.Company, error) { return v, row.Scan(&v.ID) }),
		DeleteBatch: seedlingpgx.DeleteBatch(`DELETE FROM companies WHERE id = $1`,
			func(v seedlingtest.Company) []any { return []any{v.ID} }),
	})
	seedling.MustRegisterTo(reg, seedling.Blueprint[seedlingtest.User]{
		Name: "user", Table: "users", PKField: "ID",
		Defaults: func(*seedling.Scope) seedlingtest.User { return seedlingtest.User{Name: "alice"} },
		Relations: []seedling.Relation{
			{Name: "company", Kind: seedling.BelongsTo, LocalField: "CompanyID", RefBlueprint: "company"},
		},
		InsertBatch: seedlingpgx.InsertBatch(`INSERT INTO users (company_id, name) VALUES ($1, $2) RETURNING id`,
			func(v seedlingtest.User) []any { return []any{v.CompanyID, v.Name} },
			func(row pgx.Row, v seedlingtest.User) (seedlingtest.User, error) { return v, row.Scan(&v.ID) }),
		DeleteBatch: seedlingpgx.DeleteBatch(`DELETE FROM users WHERE id = $1`,
			func(v seedlingtest.User) []any { return []any{v.ID} }),
	})
	seedling.MustRegisterTo(reg, seedling.Blueprint[seedlingtest.Project]{
		Name: "project", Table: "projects", PKField: "ID",
		Defaults: func(*seedling.Scope) seedlingtest.Project { return seedlingtest.Project{Name: "renewal"} },
		Relations: []seedling.Relation{
			{Name: "company", Kind: seedling.BelongsTo, LocalField: "CompanyID", RefBlueprint: "company"},
		},
		InsertBatch: seedlingpgx.InsertBatch(`INSERT INTO projects (company_id, name) VALUES ($1, $2) RETURNING id`,
			func(v seedlingtest.Project) []any { return []any{v.CompanyID, v.Name} },
			func(row pgx.Row, v seedlingtest.Project) (seedlingtest.Project, error) { return v, row.Scan(&v.ID) }),
		DeleteBatch: seedlingpgx.DeleteBatch(`DELETE FROM projects WHERE id = $1`,
			func(v seedlingtest.Project) []any { return []any{v.ID} }),
	})
	seedling.MustRegisterTo(reg, seedling.Blueprint[seedlingtest.Task]{
		Name: "task", Table: "tasks", PKField: "ID",
		Defaults: func(*seedling.Scope) seedlingtest.Task { return seedlingtest.Task{Title: "design", Status: "open"} },
		Relations: []seedling.Relation{
			{Name: "project", Kind: seedling.BelongsTo, LocalField: "ProjectID", RefBlueprint: "project"},
			{Name: "assignee", Kind: seedling.BelongsTo, LocalField: "AssigneeUserID", RefBlueprint: "user"},
		},
		InsertBatch: seedlingpgx.InsertBatch(`INSERT INTO tasks (project_id, assignee_user_id, title, status) VALUES ($1, $2, $3, $4) RETURNING id`,
			func(v seedlingtest.Task) []any { return []any{v.ProjectID, v.AssigneeUserID, v.Title, v.Status} },
			func(row pgx.Row, v seedlingtest.Task) (seedlingtest.Task, error) { return v, row.Scan(&v.ID) }),
		DeleteBatch: seedlingpgx.DeleteBatch(`DELETE FROM tasks WHERE id = $1`,
			func(v seedlingtest.Task) []any { return []any{v.ID} }),
	})
	return reg
}

func TestPostgresPgxInsertBatch_PersistsBatchWithResolvedKeys(t *testing.T) {
	// Arrange
	h := testutil.NewHarness(t)
	conn := pgxConn(t, h)
	tx := seedlingpgx.WithTx(t, conn)
	reg := pgxBatchRegistry()

	// Act
	result := seedling.NewSession[seedlingtest.Task](reg).InsertMany(t, tx, 50)

	// Assert
	var got int
	if err := tx.QueryRow(t.Context(), `SELECT count(*) FROM tasks t JOIN projects p ON p.id = t.project_id JOIN users u ON u.id = t.assignee_user_id`).Scan(&got); err != nil {
		t.Fatalf("count tasks: %v", err)
	}
	if got != 50 {
		t.Fatalf("got %d tasks joined to their project and user, want 50", got)
	}
	project := seedling.MustNodeAs[seedlingtest.Project](result, "project")
	for i, task := range result.Roots() {
		if task.ID == 0 || task.ProjectID != project.ID {
			t.Fatalf("root %d = %+v, want an inserted task of project %d", i, task, project.ID)
		}
	}
}

func TestPostgresPgxDeleteBatch_CleansUpCommittedBatch(t *testing.T) {
	// Arrange
	h := testutil.NewHarness(t)
	conn := pgxConn(t, h)
	reg := pgxBatchRegistry()
	result := seedling.NewSession[seedlingtest.Task](reg).InsertMany(t, conn, 20)

	// Act
	err := result.CleanupE(t.Context(), conn)
	// Assert
	if err != nil {
		t.Fatalf("CleanupE: %v", err)
	}
	for _, table := range []string{"tasks", "projects", "users", "companies"} {
		var n int
		if err := conn.QueryRow(t.Context(), "SELECT count(*) FROM "+table).Scan(&n); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		if n != 0 {
			t.Fatalf("got %d rows left in %s, want 0", n, table)
		}
	}
}

// countingTx counts the batches sent through a pgx.Tx.
type countingTx struct {
	pgx.Tx
	batches int
}

func (c *countingTx) SendBatch(ctx context.Context, b *pgx.Batch) pgx.BatchResults {
	c.batches++
	return c.Tx.SendBatch(ctx, b)
}

// countingConn counts the batches sent through a *pgx.Conn.
type countingConn struct {
	*pgx.Conn
	batches int
}

func (c *countingConn) SendBatch(ctx context.Context, b *pgx.Batch) pgx.BatchResults {
	c.batches++
	return c.Conn.SendBatch(ctx, b)
}

// presetKey offsets a scope sequence past the BIGSERIAL values other rows use.
func presetKey(s *seedling.Scope, name string) int { return 1<<40 + s.Seq(name) }

// pgxPresetRegistry registers company, user, project, and task blueprints
// whose keys come from Defaults, so their batch callbacks read nothing back
// and only queue statements on a seedlingpgx.Pipeline.
func pgxPresetRegistry() *seedling.Registry {
	reg := seedlingtest.NewRegistry()
	seedling.MustRegisterTo(reg, seedling.Blueprint[seedlingtest.Company]{
		Name: "company", Table: "companies", PKField: "ID",
		Defaults: func(s *seedling.Scope) seedlingtest.Company {
			return seedlingtest.Company{ID: presetKey(s, "company"), Name: "acme"}
		},
		InsertBatch: seedlingpgx.InsertBatch[seedlingtest.Company](`INSERT INTO companies (id, name) VALUES ($1, $2)`,
			func(v seedlingtest.Company) []any { return []any{v.ID, v.Name} }, nil),
		DeleteBatch: seedlingpgx.DeleteBatch(`DELETE FROM companies WHERE id = $1`,
			func(v seedlingtest.Company) []any { return []any{v.ID} }),
	})
	seedling.MustRegisterTo(reg, seedling.Blueprint[seedlingtest.User]{
		Name: "user", Table: "users", PKField: "ID",
		Defaults: func(s *seedling.Scope) seedlingtest.User {
			return seedlingtest.User{ID: presetKey(s, "user"), Name: "alice"}
		},
		Relations: []seedling.Relation{
			{Name: "company", Kind: seedling.BelongsTo, LocalField: "CompanyID", RefBlueprint: "company"},
		},
		InsertBatch: seedlingpgx.InsertBatch[seedlingtest.User](`INSERT INTO users (id, company_id, name) VALUES ($1, $2, $3)`,
			func(v seedlingtest.User) []any { return []any{v.ID, v.CompanyID, v.Name} }, nil),
		DeleteBatch: seedlingpgx.DeleteBatch(`DELETE FROM users WHERE id = $1`,
			func(v seedlingtest.User) []any { return []any{v.ID} }),
	})
	seedling.MustRegisterTo(reg, seedling.Blueprint[seedlingtest.Project]{
		Name: "project", Table: "projects", PKField: "ID",
		Defaults: func(s *seedling.Scope) seedlingtest.Project {
			return seedlingtest.Project{ID: presetKey(s, "project"), Name: "renewal"}
		},
		Relations: []seedling.Relation{
			{Name: "company", Kind: seedling.BelongsTo, LocalField: "CompanyID", RefBlueprint: "company"},
		},
		InsertBatch: seedlingpgx.InsertBatch[seedlingtest.Project](`INSERT INTO projects (id, company_id, name) VALUES ($1, $2, $3)`,
			func(v seedlingtest.Project) []any { return []any{v.ID, v.CompanyID, v.Name} }, nil),
		DeleteBatch: seedlingpgx.DeleteBatch(`DELETE FROM projects WHERE id = $1`,
			func(v seedlingtest.Project) []any { return []any{v.ID} }),
	})
	seedling.MustRegisterTo(reg, seedling.Blueprint[seedlingtest.Task]{
		Name: "task", Table: "tasks", PKField: "ID",
		Defaults: func(s *seedling.Scope) seedlingtest.Task {
			return seedlingtest.Task{ID: presetKey(s, "task"), Title: "design", Status: "open"}
		},
		Relations: []seedling.Relation{
			{Name: "project", Kind: seedling.BelongsTo, LocalField: "ProjectID", RefBlueprint: "project"},
			{Name: "assignee", Kind: seedling.BelongsTo, LocalField: "AssigneeUserID", RefBlueprint: "user"},
		},
		InsertBatch: seedlingpgx.InsertBatch[seedlingtest.Task](`INSERT INTO tasks (id, project_id, assignee_user_id, title, status) VALUES ($1, $2, $3, $4, $5)`,
			func(v seedlingtest.Task) []any { return []any{v.ID, v.ProjectID, v.AssigneeUserID, v.Title, v.Status} }, nil),
		DeleteBatch: seedlingpgx.DeleteBatch(`DELETE FROM tasks WHERE id = $1`,
			func(v seedlingtest.Task) []any { return []any{v.ID} }),
	})
	return reg
}

func TestPostgresPipeline_InsertsWholePlanInOneRoundTrip(t *testing.T) {
	// Arrange
	h := testutil.NewHarness(t)
	tx := &countingTx{Tx: seedlingpgx.WithTx(t, pgxConn(t, h))}
	reg := pgxPresetRegistry()

	// Act
	task := seedling.NewSession[seedlingtest.Task](reg).InsertOne(t, seedlingpgx.NewPipeline(tx)).Root()

	// Assert
	if tx.batches != 1 {
		t.Fatalf("got %d round trips, want 1", tx.batches)
	}
	var title string
	var companies int
	err := tx.QueryRow(t.Context(), `
SELECT t.title, (SELECT count(*) FROM companies)
FROM tasks t
JOIN projects p ON p.id = t.project_id
JOIN users u ON u.id = t.assignee_user_id
WHERE t.id = $1`, task.ID).Scan(&title, &companies)
	if err != nil {
		t.Fatalf("read task: %v", err)
	}
	if title != "design" || companies != 2 {
		t.Fatalf("got title %q and %d companies, want design and 2", title, companies)
	}
}

func TestPostgresPipeline_CleansUpCommittedBatchInOneRoundTrip(t *testing.T) {
	// Arrange
	h := testutil.NewHarness(t)
	conn := &countingConn{Conn: pgxConn(t, h)}
	pipeline := seedlingpgx.NewPipeline(conn)
	reg := pgxPresetRegistry()
	result := seedling.NewSession[seedlingtest.Task](reg).InsertMany(t, pipeline, 10)

	// Act
	err := result.CleanupE(t.Context(), pipeline)
	// Assert
	if err != nil {
		t.Fatalf("CleanupE: %v", err)
	}
	if conn.batches != 2 {
		t.Fatalf("got %d round trips, want one to insert and one to clean up", conn.batches)
	}
	for _, table := range []string{"tasks", "projects", "users", "companies"} {
		var n int
		if err := conn.QueryRow(t.Context(), "SELECT count(*) FROM "+table).Scan(&n); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		if n != 0 {
			t.Fatalf("got %d rows left in %s, want 0", n, table)
		}
	}
}

// countingPool counts the batches sent through a pool rather than through a
// transaction it began.
type countingPool struct {
	*pgxpool.Pool
	batches int
}

func (c *countingPool) SendBatch(ctx context.Context, b *pgx.Batch) pgx.BatchResults {
	c.batches++
	return c.Pool.SendBatch(ctx, b)
}

func TestPostgresWithPipeline_BeginsInsertsAndRollsBack(t *testing.T) {
	// Arrange
	h := testutil.NewHarness(t)
	pgxPool, err := pgxpool.New(t.Context(), pgxConn(t, h).Config().ConnString())
	if err != nil {
		t.Fatalf("open pool: %v", err)
	}
	t.Cleanup(pgxPool.Close)
	pool := &countingPool{Pool: pgxPool}
	reg := pgxPresetRegistry()
	countTasks := func(t *testing.T, db interface {
		QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	},
	) int {
		t.Helper()
		var n int
		if err := db.QueryRow(t.Context(), `SELECT count(*) FROM tasks`).Scan(&n); err != nil {
			t.Fatalf("count tasks: %v", err)
		}
		return n
	}

	t.Run("insert", func(t *testing.T) {
		// Act
		db := seedlingpgx.WithPipeline(t, pool)
		seedling.NewSession[seedlingtest.Task](reg).InsertOne(t, db)

		// Assert
		if pool.batches != 1 {
			t.Fatalf("got %d batches, want one that begins and inserts", pool.batches)
		}
		tx, err := db.Tx(t.Context())
		if err != nil {
			t.Fatalf("Tx: %v", err)
		}
		if inTx, outside := countTasks(t, tx), countTasks(t, pgxPool); inTx != 1 || outside != 0 {
			t.Fatalf("got %d tasks in the transaction and %d outside, want 1 and 0", inTx, outside)
		}
	})

	t.Run("failed insert", func(t *testing.T) {
		db := seedlingpgx.WithPipeline(t, pool)
		_, err := seedling.NewSession[seedlingtest.Task](reg).InsertOneE(t.Context(), db,
			seedling.Use("project", seedlingtest.Project{ID: 987654}))
		if !errors.Is(err, seedling.ErrInsertFailed) {
			t.Fatalf("got %v, want ErrInsertFailed for the missing project", err)
		}
	})

	if got := countTasks(t, pgxPool); got != 0 {
		t.Fatalf("got %d tasks after the tests, want 0", got)
	}
	if acquired := pgxPool.Stat().AcquiredConns(); acquired != 0 {
		t.Fatalf("got %d connections still acquired, want 0", acquired)
	}
}
