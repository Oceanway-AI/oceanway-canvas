package app

import (
	"testing"

	"yingce/backend/internal/model"
)

func TestDramaJobQueueProjectsAuthoritativeTextSettlement(t *testing.T) {
	s, db, _, _ := creationTestService(t)
	rows := []model.Task{
		{ID: "released-text", UserID: "user", Provider: "platform", Type: "canvas_text", Status: model.TaskStatusFailed, ResultJSON: `{"fundsState":"released","settledPoints":"0"}`},
		{ID: "unknown-text", UserID: "user", Provider: "platform", Type: "canvas_text", Status: model.TaskStatusFailed, ResultJSON: `{}`},
		{ID: "another-user-text", UserID: "other", Provider: "platform", Type: "canvas_text", Status: model.TaskStatusFailed, ResultJSON: `{"fundsState":"released","settledPoints":"0"}`},
	}
	views := []DramaJobView{}
	for _, task := range rows {
		if err := db.Create(&task).Error; err != nil {
			t.Fatal(err)
		}
		views = append(views, DramaJobView{Kind: model.DramaJobScript, Status: model.DramaJobFailed, TaskID: task.ID})
	}
	if err := s.attachDramaProviderStages("user", views); err != nil {
		t.Fatal(err)
	}
	if views[0].SettledPoints != "0" || views[1].SettledPoints != "" || views[2].SettledPoints != "" {
		t.Fatalf("queue amounts must use owned authoritative results: %q, %q, %q", views[0].SettledPoints, views[1].SettledPoints, views[2].SettledPoints)
	}
}
