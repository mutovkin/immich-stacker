// Package postgrestest gives each test an empty PostgreSQL database.
package postgrestest

import (
	"context"
	"crypto/rand"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// serverVariable holds the connection string of a server on which the tests may create
// databases. "task test" starts a temporary one.
const serverVariable = "TEST_DATABASE_URL"

// Database creates an empty database, removes it after the test and returns its connection
// string. Without a server it skips the test, but fails it in CI.
func Database(t *testing.T) string {
	t.Helper()
	server := os.Getenv(serverVariable)
	if server == "" {
		if os.Getenv("CI") != "" {
			t.Fatalf("%s is not set", serverVariable)
		}
		t.Skipf("%s is not set; use \"task test\"", serverVariable)
	}
	config, err := pgx.ParseConfig(server)
	if err != nil {
		t.Fatal(err)
	}
	name := "test_" + strings.ToLower(rand.Text())
	execute(t, server, "CREATE DATABASE "+name)
	t.Cleanup(func() { execute(t, server, "DROP DATABASE "+name+" WITH (FORCE)") })
	if strings.Contains(server, "://") {
		return strings.Replace(server, "/"+config.Database, "/"+name, 1)
	}
	return server + " dbname=" + name // the last value counts
}

func execute(t *testing.T, server, statement string) {
	t.Helper()
	ctx := context.Background() // the context of the test has ended during its cleanup
	conn, err := pgx.Connect(ctx, server)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	if _, err := conn.Exec(ctx, statement); err != nil {
		t.Fatal(err)
	}
}
