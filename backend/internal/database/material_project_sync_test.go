package database

import (
	"errors"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

func TestMaterialProjectSyncMigration(t *testing.T) {
	db := studioSchemaDB(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(MigrateStudioSchema(db))
	must(db.Create(&model.Project{ID: "work", Name: "保留", UserID: "12", Type: "general", HomeSite: "studio"}).Error)
	must(db.Create(&model.CanvasProject{ID: "main", UserID: "12", ProjectID: "work", Title: "同名"}).Error)
	must(db.Create(&model.CanvasProject{ID: "aux", UserID: "12", ProjectID: "work", Title: "同名"}).Error)
	must(db.Create(&model.CanvasProject{ID: "free", UserID: "12", Title: "同名"}).Error)
	must(db.Create(&model.CanvasProject{ID: "team", UserID: "12", Title: "同名", PlatformWorkspaceID: "team-1"}).Error)
	must(db.Create(&model.Task{ID: "original", UserID: "12", ProjectID: "aux", Status: model.TaskStatusQueued, InputJSON: "{}"}).Error)
	archive := model.StudioRecreation{UserID: "12", Kind: "draft", Key: "draft-1", Payload: `{"name":"保留"}`, Revision: 7}
	must(db.Create(&archive).Error)
	must(db.Where("version = ?", 116).Delete(&schemaMigration{}).Error)
	must(db.Migrator().DropTable(&model.StudioMaterialProject{}))
	for range 2 {
		must(MigrateStudioSchema(db))
	}
	var saved model.StudioRecreation
	must(db.First(&saved, "user_id = ? AND kind = ? AND key = ?", archive.UserID, archive.Kind, archive.Key).Error)
	if saved.Payload != archive.Payload || saved.Revision != archive.Revision {
		t.Fatal("studio archive changed")
	}
	var keys []model.StudioMaterialProject
	must(db.Order("project_id").Find(&keys).Error)
	if len(keys) != 2 || !keys[0].Standalone || keys[0].ProjectID != "free" || keys[1].ProjectID != "work" || keys[1].Revision != 0 {
		t.Fatal(keys)
	}
	abort := errors.New("abort")
	if err := db.Transaction(func(tx *gorm.DB) error {
		if e := tx.Model(&model.Project{}).Where("id=?", "work").Update("name", "回滚").Error; e != nil {
			return e
		}
		return abort
	}); !errors.Is(err, abort) {
		t.Fatal(err)
	}
	var key model.StudioMaterialProject
	must(db.Where("project_id=?", "work").Take(&key).Error)
	if key.Wake != keys[1].Wake {
		t.Fatal("rolled-back update escaped")
	}
	var task model.Task
	must(db.First(&task, "id=?", "original").Error)
	if task.ProjectID != "aux" || task.Status != model.TaskStatusQueued || task.InputJSON != "{}" {
		t.Fatal("original task changed")
	}
}
