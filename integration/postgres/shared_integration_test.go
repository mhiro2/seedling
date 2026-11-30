//go:build integration

package postgres_test

import (
	"testing"

	"github.com/mhiro2/seedling"
	"github.com/mhiro2/seedling/integration/postgres/testutil"
	"github.com/mhiro2/seedling/seedlingpgx"
	"github.com/mhiro2/seedling/seedlingtest"
)

func TestPostgresShared_CommitsOnceForTestsInOtherTransactions(t *testing.T) {
	// Arrange
	h := testutil.NewHarness(t)
	reg := pgxBatchRegistry()
	fixtureConn := pgxConn(t, h)
	testConn := pgxConn(t, h)
	acme := seedling.NewSession[seedlingtest.Company](reg).Shared(fixtureConn, seedling.Set("Name", "acme"))

	// Act
	for _, name := range []string{"first", "second"} {
		t.Run(name, func(t *testing.T) {
			tx := seedlingpgx.WithTx(t, testConn)
			company := acme.Get(t)
			user := seedling.NewSession[seedlingtest.User](reg).InsertOne(t, tx, seedling.Use("company", company)).Root()
			var companyName string
			if err := tx.QueryRow(t.Context(), `SELECT c.name FROM users u JOIN companies c ON c.id = u.company_id WHERE u.id = $1`, user.ID).Scan(&companyName); err != nil {
				t.Fatalf("read user's company: %v", err)
			}
			if companyName != "acme" {
				t.Fatalf("got company %q, want the shared acme", companyName)
			}
		})
	}
	closeErr := acme.Close(t.Context())

	// Assert
	if closeErr != nil {
		t.Fatalf("Close: %v", closeErr)
	}
	var companies int
	if err := fixtureConn.QueryRow(t.Context(), `SELECT count(*) FROM companies`).Scan(&companies); err != nil {
		t.Fatalf("count companies: %v", err)
	}
	if companies != 0 {
		t.Fatalf("got %d companies after Close, want 0", companies)
	}
}
