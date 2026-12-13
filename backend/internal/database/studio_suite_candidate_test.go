package database

import (
	"testing"
	"yingce/backend/internal/model"
)

func TestStudio108SuiteCandidateUpgradePreservesMainCanvas(t *testing.T) {
	db := studioSchemaDB(t)
	if err := MigrateStudioSchema(db); err != nil {
		t.Fatal(err)
	}
	if CurrentStudioSchemaVersion < 109 {
		t.Fatal("explicit schema109 required")
	}
	tables := []any{&model.SuiteCandidate{}, &model.SuiteOutbox{}, &model.SuiteInbox{}}
	for _, table := range tables {
		if err := db.Migrator().DropTable(table); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Where("version > ?", 108).Delete(&schemaMigration{}).Error; err != nil {
		t.Fatal(err)
	}
	old := model.SuiteCanvasBinding{Environment: "m2", OwnerProduct: "drama", WorkspaceID: "space", ProjectID: "project", ViewRole: "main", UserID: "101", CanvasID: "original-canvas"}
	if err := db.Create(&old).Error; err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := MigrateStudioSchema(db); err != nil {
			t.Fatal(err)
		}
	}
	var actual model.SuiteCanvasBinding
	if err := db.First(&actual, "canvas_id = ?", old.CanvasID).Error; err != nil || actual.ProjectID != old.ProjectID {
		t.Fatal("main canvas changed", err)
	}
	for _, table := range tables {
		if !db.Migrator().HasTable(table) {
			t.Fatal("missing candidate table")
		}
	}
}
