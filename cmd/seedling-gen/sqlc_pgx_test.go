package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const pgxDBSource = `package db

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type DBTX interface {
	Exec(context.Context, string, ...interface{}) (pgconn.CommandTag, error)
	QueryRow(context.Context, string, ...interface{}) pgx.Row
}

type Queries struct{}

type User struct {
	ID    int64
	Email string
}
`

const pgxUserQueries = `package db

import "context"

const insertUser = ` + "`INSERT INTO users (email) VALUES ($1) RETURNING id, email`" + `

type InsertUserParams struct {
	Address string
}

func (q *Queries) InsertUser(ctx context.Context, db DBTX, arg *InsertUserParams) (*User, error) {
	row := db.QueryRow(ctx, insertUser, arg.Address)
	var i User
	err := row.Scan(&i.ID, &i.Email)
	return &i, err
}

const deleteUser = ` + "`DELETE FROM users WHERE id = $1 AND '` + \"`\" + `' <> ''`" + `

func (q *Queries) DeleteUser(ctx context.Context, db DBTX, id int64) error {
	_, err := db.Exec(ctx, deleteUser, id)
	return err
}
`

func generatePgxUsers(t *testing.T, dbSource, queries string, pgxBatch bool) (string, error) {
	t.Helper()
	dir := t.TempDir()
	for name, src := range map[string]string{"db.go": dbSource, "queries.sql.go": queries} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	info, err := ParseSqlcDir(dir)
	if err != nil {
		t.Fatalf("ParseSqlcDir: %v", err)
	}
	tables := mustParseSchema(t, `CREATE TABLE users (id BIGSERIAL PRIMARY KEY, email TEXT NOT NULL);`)
	var buf strings.Builder
	err = GenerateSqlc(&buf, "blueprints", "example.com/app/db", tables, info, pgxBatch)
	return buf.String(), err
}

func TestGenerateSqlc_PgxBatchPipelinesQueryStatements(t *testing.T) {
	// Act
	got, err := generatePgxUsers(t, pgxDBSource, pgxUserQueries, true)
	// Assert
	if err != nil {
		t.Fatalf("GenerateSqlc: %v", err)
	}
	for _, want := range []string{
		`"github.com/jackc/pgx/v5"`,
		`"github.com/mhiro2/seedling/seedlingpgx"`,
		"InsertBatch: seedlingpgx.InsertBatch(\n\t\t\t\t`INSERT INTO users (email) VALUES ($1) RETURNING id, email`,",
		// The params field is named differently from the model field it fills.
		"func(v db.User) []any { return []any{v.Email} }",
		"&inserted.ID,\n\t\t\t\t\t\t&inserted.Email,",
		// A backquote in the query cannot appear in a raw string literal.
		"DeleteBatch: seedlingpgx.DeleteBatch(\n\t\t\t\t\"DELETE FROM users WHERE id = $1 AND '`' <> ''\",",
		"func(v db.User) []any { return []any{v.ID} }",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("generated code misses %q:\n%s", want, got)
		}
	}
}

func TestGenerateSqlc_WithoutPgxBatchKeepsSingleRowCallbacks(t *testing.T) {
	// Act
	got, err := generatePgxUsers(t, pgxDBSource, pgxUserQueries, false)
	// Assert
	if err != nil {
		t.Fatalf("GenerateSqlc: %v", err)
	}
	for _, unwanted := range []string{"InsertBatch", "DeleteBatch", "seedlingpgx", pgxImportPath} {
		if strings.Contains(got, unwanted) {
			t.Errorf("generated code contains %q without --pgx-batch", unwanted)
		}
	}
}

func TestGenerateSqlc_PgxBatchReportsUnsupportedCode(t *testing.T) {
	tests := []struct {
		name     string
		dbSource string
		queries  string
		want     string
	}{
		{
			name:     "sqlc code for database/sql",
			dbSource: strings.ReplaceAll(pgxDBSource, "github.com/jackc/pgx/v5", "example.com/other/pgx"),
			queries:  pgxUserQueries,
			want:     "sql_package: pgx/v5",
		},
		{
			name:     "insert whose query text is not a constant",
			dbSource: pgxDBSource,
			queries:  strings.Replace(pgxUserQueries, "ctx, insertUser, arg", "ctx, buildQuery(), arg", 1),
			want:     `insert query for table "users"`,
		},
		{
			name:     "delete that computes its argument",
			dbSource: pgxDBSource,
			queries:  strings.Replace(pgxUserQueries, "deleteUser, id)", "deleteUser, id+1)", 1),
			want:     `delete query for table "users"`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Act
			got, err := generatePgxUsers(t, tt.dbSource, tt.queries, true)

			// Assert
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("got error %v, want one containing %q", err, tt.want)
			}
			if got != "" {
				t.Fatalf("wrote code despite the error:\n%s", got)
			}
		})
	}
}
