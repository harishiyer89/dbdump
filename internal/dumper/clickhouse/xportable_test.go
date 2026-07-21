package clickhouse

import (
	"testing"

	"github.com/littlebitlabs/dbdump/internal/config"
	"github.com/littlebitlabs/dbdump/internal/schema"
)

// TestPortableSchemaDatabaseName_CfgOverridesDBName guards against a
// regression where ApplyPortableSchema always used db.Name (the database
// the dump was taken from) and silently ignored cfg.Database, so `dbdr
// restore --schema=x.dbschema -db=some_other_name` restored into
// whatever database the dump came from instead -- confirmed live: -db
// was ignored and the restore collided with an existing database of the
// dump's original name.
func TestPortableSchemaDatabaseName_CfgOverridesDBName(t *testing.T) {
	cfg := &config.Config{Database: "talk_roundtrip"}
	db := &schema.Database{Name: "talk_16072026"}
	if got := portableSchemaDatabaseName(cfg, db); got != "talk_roundtrip" {
		t.Errorf("portableSchemaDatabaseName = %q, want %q (cfg.Database should win)", got, "talk_roundtrip")
	}
}

func TestPortableSchemaDatabaseName_FallsBackToDBName(t *testing.T) {
	cfg := &config.Config{}
	db := &schema.Database{Name: "talk_16072026"}
	if got := portableSchemaDatabaseName(cfg, db); got != "talk_16072026" {
		t.Errorf("portableSchemaDatabaseName = %q, want %q (fall back to db.Name when cfg.Database is unset)", got, "talk_16072026")
	}
}
