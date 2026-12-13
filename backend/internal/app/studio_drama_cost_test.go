package app

import (
	"testing"
	"yingce/backend/internal/model"
)

func TestStudioDramaDisplaysOriginalSettledPoints(t *testing.T) {
	s, db, _, _ := creationTestService(t)
	for _, v := range []model.Task{
		{ID: "video-bill", UserID: "owner", Type: "canvas_video", Provider: "platform", Status: model.TaskStatusSucceeded, ResultJSON: `{"fundsState":"settled","settledPoints":"1295.8154"}`},
		{ID: "unsettled", UserID: "owner", Type: "canvas_video", Provider: "platform", Status: model.TaskStatusRunning, ResultJSON: `{"fundsState":"reserved","settledPoints":"0"}`},
		{ID: "foreign", UserID: "other", Type: "canvas_video", Provider: "platform", Status: model.TaskStatusSucceeded, ResultJSON: `{"fundsState":"settled","settledPoints":"25"}`},
		{ID: "failed-image", UserID: "owner", Type: "canvas_image", Provider: "platform", Status: model.TaskStatusFailed, Error: "模型供应服务暂不可用", ResultJSON: `{"executionState":"failed","fundsState":"released"}`},
		{ID: "failed-video", UserID: "owner", Type: "canvas_video", Provider: "platform", Status: model.TaskStatusFailed, ResultJSON: `{"executionState":"failed","fundsState":"released"}`},
		{ID: "archive-failed", UserID: "owner", Type: "canvas_image", Provider: "platform", Status: model.TaskStatusFailed, ResultJSON: `{"executionState":"succeeded","fundsState":"settled","settledPoints":"25"}`},
	} {
		if err := db.Create(&v).Error; err != nil {
			t.Fatal(err)
		}
	}
	views := []DramaJobView{{TaskID: "video-bill", Kind: model.DramaJobSegmentVideo}, {TaskID: "unsettled", Kind: model.DramaJobSegmentVideo}, {TaskID: "foreign", Kind: model.DramaJobSegmentVideo}, {TaskID: "failed-image", Status: model.DramaJobFailed}, {TaskID: "failed-video", Status: model.DramaJobFailed}, {TaskID: "archive-failed", Status: model.DramaJobFailed}}
	if err := s.attachDramaProviderStages("owner", views); err != nil {
		t.Fatal(err)
	}
	if views[0].SettledPoints != "1295.8154" || views[1].SettledPoints != "" || views[2].SettledPoints != "" {
		t.Fatalf("wrong or unowned settlement: %+v", views)
	}
	if views[0].FundsState != "settled" || views[1].FundsState != "reserved" || views[2].FundsState != "" {
		t.Fatalf("wrong or unowned funds state: %+v", views)
	}
	for _, view := range views[3:5] {
		if view.FundsState != "released" || view.SettledPoints != "" {
			t.Fatalf("failed media receipt lost its uncharged state: %+v", view)
		}
	}
	if views[5].FundsState != "settled" || views[5].SettledPoints != "25" {
		t.Fatal("an archive failure must not erase successful generation billing")
	}
	task, err := s.repo.TaskForUser("owner", "failed-image")
	if err != nil {
		t.Fatal(err)
	}
	detail := dramaJobTaskView(task, nil)
	if detail.FundsState != views[3].FundsState || detail.SettledPoints != views[3].SettledPoints || detail.Error != task.Error {
		t.Fatal("attempt details must retain the same funds state and failure reason")
	}
	var segment DramaJobView
	copyDramaJobProgress(&segment, views[0])
	if segment.SettledPoints != "1295.8154" || segment.FundsState != "settled" {
		t.Fatal("segment projection dropped the authoritative settlement")
	}
	copyDramaJobProgress(&segment, views[4])
	if segment.FundsState != "released" || segment.SettledPoints != "" {
		t.Fatal("segment projection dropped the failed media funds state")
	}
	copyDramaJobProgress(&segment, views[3])
	if segment.Error != "模型供应服务暂不可用" {
		t.Fatal("segment and queue must show the same original failure reason")
	}
	for _, tc := range []struct {
		name, attempts, want string
		attempt              int
	}{
		{"canceled_before_submission", "", "not_applicable", 0},
		{"explicit_empty_attempts", "[]", "not_applicable", 0},
		{"prior_submission", `[{"taskId":"previous"}]`, "", 0},
		{"attempt_started", "", "", 1},
		{"invalid_history", "{", "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			canceled := []DramaJobView{dramaJobView(model.DramaJob{Status: model.DramaJobCanceled, AttemptsJSON: tc.attempts, Attempt: tc.attempt})}
			if err := s.attachDramaProviderStages("owner", canceled); err != nil {
				t.Fatal(err)
			}
			if canceled[0].FundsState != tc.want {
				t.Fatalf("cancellation billing must reflect actual submission evidence: %+v", canceled[0])
			}
		})
	}
}
