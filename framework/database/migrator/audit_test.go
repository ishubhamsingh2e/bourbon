package migrator

import "testing"

func TestInspectSQLDetectsDestructiveOps(t *testing.T) {
	findings := InspectSQL("20261204_drop.sql", `
ALTER TABLE users ADD COLUMN bio TEXT;
ALTER TABLE users DROP COLUMN legacy_id;
DROP TABLE old_sessions;
`)
	if len(findings) != 2 {
		t.Fatalf("expected 2 destructive findings, got %d: %+v", len(findings), findings)
	}

	if got := InspectSQL("allowed.sql", "-- +bourbon allow-destructive\nDROP TABLE temp_cache;"); len(got) != 0 {
		t.Fatalf("expected allow-destructive comment to suppress findings, got %+v", got)
	}
}
