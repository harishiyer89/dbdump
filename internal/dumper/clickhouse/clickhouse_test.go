package clickhouse

import "testing"

func TestInternalDatabases_ExcludesKnownSystemDatabases(t *testing.T) {
	for _, name := range []string{"system", "information_schema", "INFORMATION_SCHEMA", "default"} {
		if !internalDatabases[name] {
			t.Errorf("expected %q to be treated as an internal database", name)
		}
	}
}

func TestInternalDatabases_DoesNotExcludeRealNames(t *testing.T) {
	for _, name := range []string{"analytics", "billing", "logs", "my_default_db"} {
		if internalDatabases[name] {
			t.Errorf("did not expect %q to be treated as an internal database", name)
		}
	}
}
