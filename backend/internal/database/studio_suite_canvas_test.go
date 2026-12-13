package database

import (
	"testing"
	"yingce/backend/internal/model"
)

func TestStudio107SuiteCanvasUpgradeKeepsSourceAdoptions(t *testing.T) {
	db := studioSchemaDB(t)
	if err := MigrateStudioSchema(db); err != nil {
		t.Fatal(err)
	}
	if CurrentStudioSchemaVersion < 108 {
		t.Fatal("explicit schema108 required")
	}
	for _, table := range []any{&model.SuiteCanvasBinding{}, &model.SuiteHandoff{}, &model.SuiteEntryTicket{}} {
		if err := db.Migrator().DropTable(table); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Where("version > ?", 107).Delete(&schemaMigration{}).Error; err != nil {
		t.Fatal(err)
	}
	old := model.SuiteAdoption{ID: "keep-adoption", Environment: "m2", Product: "drama", UserID: "101", WorkspaceID: "space-101", ProjectID: "keep-project", CommandID: "keep-command", PayloadDigest: "keep", CandidateID: "keep-candidate", CandidateVersion: 1, TargetJSON: `{}`, ResourceID: "keep-resource", SlotRevision: 2}
	if err := db.Create(&old).Error; err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := MigrateStudioSchema(db); err != nil {
			t.Fatal(err)
		}
	}
	var actual model.SuiteAdoption
	if err := db.First(&actual, "id = ?", old.ID).Error; err != nil {
		t.Fatal(err)
	}
	if actual.CandidateID != old.CandidateID || actual.ResourceID != old.ResourceID || actual.SlotRevision != 2 {
		t.Fatal("original adoption changed")
	}
	for _, table := range []any{&model.SuiteCanvasBinding{}, &model.SuiteHandoff{}, &model.SuiteEntryTicket{}} {
		if !db.Migrator().HasTable(table) {
			t.Fatal("missing handoff table")
		}
	}
}
