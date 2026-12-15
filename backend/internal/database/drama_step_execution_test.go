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
	cast := model.DramaCast{ID: "cast", ProjectID: p.ProjectID, Kind: "character", Name: "演员", ImageStatus: "ready", ImageResourceID: "original-image", Revision: 7}
	job := model.DramaJob{ID: "job", ProjectID: p.ProjectID, Status: "queued", TaskID: "original-task"}
	for _, row := range []any{&model.Project{ID: p.ProjectID, UserID: p.UserID}, &p, &job} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	// Native asset versions own these fields after v114. Seed the original row.
	if err := db.Table("drama_casts").Create(map[string]any{
		"id": cast.ID, "project_id": cast.ProjectID, "kind": cast.Kind, "name": cast.Name,
		"image_status": cast.ImageStatus, "image_resource_id": cast.ImageResourceID,
		"aliases_json": "[]", "revision": cast.Revision,
	}).Error; err != nil {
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
	if savedCast.ImageResourceID != cast.ImageResourceID || savedCast.Revision != cast.Revision || savedJob.RunWhilePaused || savedJob.Status != job.Status || savedJob.TaskID != job.TaskID {
		t.Fatal("existing work changed or queue resumed")
	}
}
