package migrate

import (
	"reflect"
	"testing"
)

func TestCreatedIndexes(t *testing.T) {
	got := createdIndexes([]string{
		`CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS Idx_A ON t (id)`,
		`create index concurrently "My Idx" on t (id)`,
		`CREATE INDEX CONCURRENTLY s."I" ON t (id)`,
		`CREATE INDEX CONCURRENTLY ON t (id)`,
		`DROP INDEX CONCURRENTLY x`,
	})
	want := []string{`"idx_a"`, `"My Idx"`, `"s"."I"`}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%q", got)
	}
}
