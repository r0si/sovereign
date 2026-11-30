package dbtest

import (
	"testing"
)

func TestOpenIsolatesSchemas(t *testing.T) {
	first, firstSchema := Open(t)
	second, secondSchema := Open(t)
	if firstSchema == secondSchema {
		t.Fatalf("two Open calls shared schema %q", firstSchema)
	}
	if err := first.Exec("CREATE TABLE dbtest_probe (id integer)").Error; err != nil {
		t.Fatal(err)
	}
	var exists bool
	if err := second.Raw("SELECT EXISTS (SELECT 1 FROM information_schema.tables WHERE table_schema = current_schema() AND table_name = 'dbtest_probe')").Scan(&exists).Error; err != nil {
		t.Fatal(err)
	}
	if exists {
		t.Fatal("table created in one test schema leaked into another")
	}
}
