package postgrestest

import "testing"

func TestWithDatabase(t *testing.T) {
	t.Parallel()
	for server, want := range map[string]string{
		"postgres://postgres@127.0.0.1:5432/postgres":      "postgres://postgres@127.0.0.1:5432/new",
		"postgresql://postgres@localhost?sslmode=disable":  "postgresql://postgres@localhost/new?sslmode=disable",
		"host=/tmp/postgres user=postgres dbname=postgres": "host=/tmp/postgres user=postgres dbname=postgres dbname=new",
	} {
		if got, err := withDatabase(server, "new"); err != nil || got != want {
			t.Errorf("withDatabase(%q) = %q, %v, want %q", server, got, err, want)
		}
	}
}
