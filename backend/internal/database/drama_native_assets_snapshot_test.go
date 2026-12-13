package database

import (
	"database/sql"
	"fmt"
	"os"
	"testing"

	"gorm.io/gorm"
)

// Explicit local acceptance only. Public is read inside a consistent snapshot;
// DDL/migration writes are confined to testdb.Open's disposable schema. No API,
// scheduler, provider or worker is started against this copy.
func TestDramaNativeAssetSnapshotUpgrade(t *testing.T) {
	if os.Getenv("CANVAS_NATIVE_ASSET_SNAPSHOT") != "1" {
		t.Skip("explicit read-only source snapshot required")
	}
	db := studioSchemaDB(t)
	tables := []string{"schema_migrations", "projects", "project_units", "drama_productions", "drama_casts", "drama_takes", "drama_episodes", "drama_shots", "drama_segments", "assets", "asset_versions", "asset_representations", "project_asset_links", "character_voice_bindings", "voice_profiles", "resources", "canvas_projects", "tasks", "drama_jobs", "drama_commands", "studio_executions", "cloud_agent_executions"}
	err := db.Transaction(func(tx *gorm.DB) error {
		var version int
		if err := tx.Raw("SELECT MAX(version) FROM public.schema_migrations").Scan(&version).Error; err != nil {
			return err
		}
		if version != 113 {
			return fmt.Errorf("source schema must be 113, got %d", version)
		}
		for _, table := range tables {
			if err := tx.Exec(`CREATE TABLE "` + table + `" (LIKE public."` + table + `" INCLUDING ALL)`).Error; err != nil {
				return err
			}
			if err := tx.Exec(`INSERT INTO "` + table + `" SELECT * FROM public."` + table + `"`).Error; err != nil {
				return err
			}
		}
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
	if err != nil {
		t.Fatal(err)
	}
	read := func(table string) map[string]int {
		var rows []struct {
			Digest string
			Count  int
		}
		exclude := ""
		if table == "drama_casts" {
			exclude = " - 'asset_id'"
		}
		if table == "drama_takes" {
			exclude = " - 'asset_version_id'"
		}
		if err := db.Raw(`SELECT md5((to_jsonb(t)` + exclude + `)::text) AS digest, COUNT(*) AS count FROM "` + table + `" t GROUP BY 1`).Scan(&rows).Error; err != nil {
			t.Fatalf("snapshot %s: %v", table, err)
		}
		result := map[string]int{}
		for _, row := range rows {
			result[row.Digest] = row.Count
		}
		return result
	}
	count := func(rows map[string]int) int {
		n := 0
		for _, value := range rows {
			n += value
		}
		return n
	}
	before := map[string]map[string]int{}
	for _, table := range tables[1:] {
		before[table] = read(table)
	}
	if err := MigrateStudioSchema(db); err != nil {
		t.Fatal(err)
	}
	additive := map[string]bool{"assets": true, "asset_versions": true, "asset_representations": true, "project_asset_links": true, "character_voice_bindings": true}
	for _, table := range tables[1:] {
		after := read(table)
		for digest, amount := range before[table] {
			if after[digest] < amount {
				t.Fatalf("existing %s row changed", table)
			}
		}
		if !additive[table] && count(after) != count(before[table]) {
			t.Fatalf("unexpected %s row count change", table)
		}
		t.Logf("%s: %d -> %d; all prior rows unchanged", table, count(before[table]), count(after))
	}
	var invalid int64
	if err := db.Raw("SELECT COUNT(*) FROM drama_casts c LEFT JOIN assets a ON a.id=c.asset_id WHERE a.id IS NULL OR a.primary_version_id='' OR a.user_id<>(SELECT user_id FROM projects WHERE id=c.project_id)").Scan(&invalid).Error; err != nil || invalid != 0 {
		t.Fatalf("invalid native bindings: %d, %v", invalid, err)
	}
	if err := MigrateStudioSchema(db); err != nil {
		t.Fatal(err)
	}
}
