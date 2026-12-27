package database

import (
	"testing"
	"yingce/backend/internal/model"
)

func TestStudioSchema113ManualWaitingPreservesWork(t *testing.T) {
	db := studioSchemaDB(t)
	if err := MigrateStudioSchema(db); err != nil {
		t.Fatal(err)
	}
	p := model.DramaProduction{ProjectID: "project", UserID: "owner", Status: "paused", SettingsJSON: `{"mediaMode":"auto","autoEpisodeIds":["ep"],"custom":"kept"}`, PauseReason: "local_edit", Revision: 4}
	cast := model.DramaCast{ID: "cast", ProjectID: p.ProjectID, Kind: "character", Name: "历史角色", ImageStatus: "ready", ImageResourceID: "original-image", Revision: 7}
	job := model.DramaJob{ID: "job", ProjectID: p.ProjectID, Status: "queued", TaskID: "original-task"}
	for _, row := range []any{&model.Project{ID: p.ProjectID, UserID: p.UserID, Name: "原作品", Type: "short-drama"}, &p, &cast, &job} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	// The current model deliberately cannot write pre-114 definition/media
	// columns. Recreate actual legacy data before running both upgrades.
	if err := db.Exec("UPDATE drama_casts SET name = ?, image_resource_id = ? WHERE id = ?", cast.Name, cast.ImageResourceID, cast.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Where("version >= ?", 113).Delete(&schemaMigration{}).Error; err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := MigrateStudioSchema(db); err != nil {
			t.Fatal(err)
		}
	}
	var saved model.DramaProduction
	var savedCast model.DramaCast
	var savedJob model.DramaJob
	if err := db.First(&saved, "project_id = ?", p.ProjectID).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.First(&savedCast, "id = ?", cast.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.First(&savedJob, "id = ?", job.ID).Error; err != nil {
		t.Fatal(err)
	}
	if saved.Status != model.DramaStatusWaiting || saved.PauseReason != "" || saved.Revision != 5 || saved.SettingsJSON != `{"custom":"kept","mediaMode":"manual","reviewMode":"auto"}` {
		t.Fatalf("migration: %+v", saved)
	}
	if savedCast.AssetID == "" || savedCast.ImageResourceID != cast.ImageResourceID || savedCast.Revision != cast.Revision || savedJob.RunWhilePaused || savedJob.Status != job.Status || savedJob.TaskID != job.TaskID {
		t.Fatal("existing work changed or queue resumed")
	}
}
