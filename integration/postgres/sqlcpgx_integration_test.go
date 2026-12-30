//go:build integration

package postgres_test

import (
	"fmt"
	"testing"

	"github.com/mhiro2/seedling"
	"github.com/mhiro2/seedling/integration/postgres/sqlcpgx/blueprints"
	"github.com/mhiro2/seedling/integration/postgres/sqlcpgx/db"
	"github.com/mhiro2/seedling/integration/postgres/testutil"
	"github.com/mhiro2/seedling/seedlingpgx"
)

func TestPostgresGeneratedPgxBatch_InsertsAndDeletesOneBatchPerRun(t *testing.T) {
	// Arrange
	h := testutil.NewHarness(t)
	reg := seedling.NewRegistry()
	blueprints.NewBlueprints().MustRegister(reg)
	tx := &countingTx{Tx: seedlingpgx.WithTx(t, pgxConn(t, h))}
	const n = 50

	// Act
	result := seedling.NewSession[db.Task](reg).InsertMany(t, tx, n,
		seedling.SeqRef("project", func(i int) []seedling.Option {
			return []seedling.Option{seedling.Set("Name", fmt.Sprintf("project-%d", i))}
		}))
	insertBatches := tx.batches

	// Assert
	for i, task := range result.Roots() {
		var got db.Task
		err := tx.QueryRow(t.Context(), `SELECT t.id, t.project_id, t.assignee_user_id, t.title, t.status
FROM tasks t JOIN projects p ON p.id = t.project_id JOIN users u ON u.id = t.assignee_user_id
WHERE t.id = $1`, task.ID).Scan(&got.ID, &got.ProjectID, &got.AssigneeUserID, &got.Title, &got.Status)
		if err != nil {
			t.Fatalf("read task %d: %v", i, err)
		}
		if got != task {
			t.Fatalf("task %d: stored %+v, want the returned %+v", i, got, task)
		}
	}
	// Companies, projects, and tasks are batched; the shared user is a run of
	// one record and goes through Insert.
	if insertBatches != 3 {
		t.Errorf("got %d insert batches, want 3", insertBatches)
	}

	result.Cleanup(t, tx)
	for _, table := range []string{"tasks", "projects", "users", "companies"} {
		var rows int
		if err := tx.QueryRow(t.Context(), "SELECT count(*) FROM "+table).Scan(&rows); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		if rows != 0 {
			t.Errorf("got %d rows left in %s after cleanup, want 0", rows, table)
		}
	}
	if deletes := tx.batches - insertBatches; deletes != 3 {
		t.Errorf("got %d delete batches, want 3", deletes)
	}
}

func TestPostgresGeneratedPgxBatch_HandlesCompositeKeys(t *testing.T) {
	// Arrange
	h := testutil.NewHarness(t)
	reg := seedling.NewRegistry()
	blueprints.NewBlueprints().MustRegister(reg)
	tx := seedlingpgx.WithTx(t, pgxConn(t, h))

	// Act
	result := seedling.NewSession[db.ArticleTag](reg).InsertMany(t, tx, 3,
		seedling.SeqRef("tag", func(i int) []seedling.Option {
			return []seedling.Option{seedling.Set("Name", fmt.Sprintf("tag-%d", i))}
		}))

	// Assert
	count := func() int {
		t.Helper()
		var rows int
		if err := tx.QueryRow(t.Context(), `SELECT count(*) FROM article_tags JOIN tags ON tags.id = tag_id`).Scan(&rows); err != nil {
			t.Fatalf("count article_tags: %v", err)
		}
		return rows
	}
	if got := count(); got != 3 {
		t.Fatalf("got %d article_tags, want 3", got)
	}
	result.Cleanup(t, tx)
	if got := count(); got != 0 {
		t.Fatalf("got %d article_tags after cleanup, want 0", got)
	}
}

func TestPostgresGeneratedPresetKeys_InsertAndCleanUpInOneRoundTrip(t *testing.T) {
	// Arrange
	h := testutil.NewHarness(t)
	reg := seedling.NewRegistry()
	blueprints.NewBlueprints().MustRegister(reg)
	conn := &countingConn{Conn: pgxConn(t, h)}
	pipeline := seedlingpgx.WithPipeline(t, conn)

	// Act: the member and its team are queued behind BEGIN.
	result := seedling.NewSession[db.Member](reg).InsertOne(t, pipeline)

	// Assert
	if conn.batches != 1 {
		t.Fatalf("got %d batches, want one that begins and inserts", conn.batches)
	}
	member := result.Root()
	stored := func() (n int) {
		t.Helper()
		if err := pipeline.QueryRow(t.Context(), `SELECT count(*) FROM members m JOIN teams ON teams.id = m.team_id WHERE m.id = $1 AND m.name = $2`,
			member.ID, member.Name).Scan(&n); err != nil {
			t.Fatalf("count members: %v", err)
		}
		return n
	}
	if got := stored(); got != 1 {
		t.Fatalf("got %d members with the returned key %v, want 1", got, member.ID)
	}
	result.Cleanup(t, pipeline)
	if got := stored(); got != 0 {
		t.Fatalf("got %d members after cleanup, want 0", got)
	}
}

func TestPostgresGeneratedPresetKeys_ReadBackDatabaseDefaults(t *testing.T) {
	// Arrange
	h := testutil.NewHarness(t)
	reg := seedling.NewRegistry()
	blueprints.NewBlueprints().MustRegister(reg)
	pipeline := seedlingpgx.WithPipeline(t, pgxConn(t, h))

	// Act
	badge := seedling.NewSession[db.Badge](reg).InsertOne(t, pipeline).Root()

	// Assert
	if !badge.ID.Valid || !badge.IssuedAt.Valid {
		t.Fatalf("got %+v, want the preset key and the issued_at the database set", badge)
	}
}
