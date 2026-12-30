package database

import (
	"testing"
	"yingce/backend/internal/model"
)

func TestDramaNativeAssetUpgradePreservesIdentitiesAndHistory(t *testing.T) {
	db := studioSchemaDB(t)
	if err := MigrateStudioSchema(db); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Project{ID: "film", UserID: "owner"}).Error; err != nil {
		t.Fatal(err)
	}
	// Populate the pre-upgrade columns explicitly: they are no longer writable
	// through DramaCast after the native asset becomes authoritative.
	for _, row := range []map[string]any{
		{"id": "actor", "project_id": "film", "kind": "character", "name": "甲", "appearance": "黑衣", "aliases_json": "[]", "revision": 7, "image_resource_id": "image", "image_status": "ready"},
		{"id": "look", "project_id": "film", "parent_id": "actor", "kind": "character", "name": "甲", "look_name": "晚装", "appearance": "白衣", "aliases_json": "[]", "revision": 4},
		{"id": "place", "project_id": "film", "kind": "scene", "name": "门前", "aliases_json": "[]"},
		{"id": "prop", "project_id": "film", "kind": "prop", "name": "钥匙", "aliases_json": "[]"},
	} {
		if err := db.Table("drama_casts").Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	take := model.DramaTake{ID: "history", ProjectID: "film", Kind: "cast", OwnerID: "actor", ResourceID: "old-image", TaskID: "original-task", Version: 1, Prompt: "original prompt"}
	if err := db.Create(&take).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Where("version >= ?", 114).Delete(&schemaMigration{}).Error; err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := MigrateStudioSchema(db); err != nil {
			t.Fatal(err)
		}
	}
	var casts []model.DramaCast
	if err := db.Find(&casts).Error; err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, cast := range casts {
		if cast.AssetID == "" || seen[cast.AssetID] {
			t.Fatal("missing/merged native identity")
		}
		seen[cast.AssetID] = true
	}
	var actor, look model.DramaCast
	db.First(&actor, "id = ?", "actor")
	db.First(&look, "id = ?", "look")
	if actor.Revision != 7 || actor.ImageResourceID != "image" || actor.ImageStatus != "ready" || look.ParentID != "actor" || look.LookName != "晚装" || look.Revision != 4 {
		t.Fatal("film usage modified")
	}
	var saved model.DramaTake
	db.First(&saved, "id = ?", take.ID)
	if saved.AssetVersionID == "" || saved.TaskID != take.TaskID || saved.Prompt != take.Prompt || saved.ResourceID != take.ResourceID {
		t.Fatal("history changed")
	}
	for _, expectation := range []struct {
		table any
		count int64
	}{{&model.Asset{}, 4}, {&model.AssetVersion{}, 5}, {&model.ProjectAssetLink{}, 4}, {&model.AssetRepresentation{}, 2}, {&model.Task{}, 0}, {&model.DramaJob{}, 0}} {
		var count int64
		if err := db.Model(expectation.table).Count(&count).Error; err != nil {
			t.Fatal(err)
		}
		if count != expectation.count {
			t.Fatalf("%T count=%d want=%d", expectation.table, count, expectation.count)
		}
	}
}
