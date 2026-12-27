package database

import (
	"testing"
	"yingce/backend/internal/model"
)

func TestStudio106SuiteSlotsUpgradePreservesOriginalFacts(t *testing.T) {
	db := studioSchemaDB(t)
	if err := MigrateStudioSchema(db); err != nil {
		t.Fatal(err)
	}
	if CurrentStudioSchemaVersion < 107 {
		t.Fatal("suite slots require an explicit schema107 upgrade")
	}
	columns := []struct {
		table any
		field string
	}{{&model.DramaShot{}, "StillRevision"}, {&model.DramaShot{}, "StillAdoptionID"}, {&model.EcommerceProject{}, "TargetProductID"}, {&model.EcommerceProject{}, "MainImageRevision"}, {&model.EcommerceProject{}, "MainImageAdoptionID"}}
	for _, column := range columns {
		if err := db.Migrator().DropColumn(column.table, column.field); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Migrator().DropTable(&model.SuiteAdoption{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Where("version > ?", 106).Delete(&schemaMigration{}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO drama_shots (id, project_id, episode_id, dialogue) VALUES ('old-shot','old-project','old-episode','Keep original dialogue')`).Error; err != nil {
		t.Fatal(err)
	}
	restoreLegacyCommerceHeader(t, db)
	if err := db.Exec(`INSERT INTO ecommerce_projects (id,user_id,name,status,draft_json,plan_json,revision) VALUES ('old-product','101','Keep name','draft','{"brand":"Keep brand"}','{"images":[{"id":"keep-result"}]}',7)`).Error; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := MigrateStudioSchema(db); err != nil {
			t.Fatal(err)
		}
	}
	for _, column := range []string{"name", "status", "created_at", "updated_at"} {
		if db.Migrator().HasColumn("ecommerce_projects", column) {
			t.Fatalf("shared project header still duplicated: %s", column)
		}
	}
	var shot model.DramaShot
	var project model.EcommerceProject
	if err := db.First(&shot, "id = ?", "old-shot").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.First(&project, "id = ?", "old-product").Error; err != nil {
		t.Fatal(err)
	}
	if shot.Dialogue != "Keep original dialogue" || shot.StillRevision != 0 || shot.StillAdoptionID != "" || project.TargetProductID != "" || project.Revision != 7 || project.MainImageRevision != 0 || project.MainImageAdoptionID != "" || project.DraftJSON != `{"brand":"Keep brand"}` || project.PlanJSON != `{"images":[{"id":"keep-result"}]}` {
		t.Fatal("upgrade changed original facts or fabricated product/adoption identity")
	}
	if !db.Migrator().HasTable(&model.SuiteAdoption{}) || !db.Migrator().HasIndex(&model.SuiteAdoption{}, "idx_suite_adoption_command") {
		t.Fatal("missing immutable command history")
	}
}
