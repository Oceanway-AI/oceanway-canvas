package app

import (
	"strings"
	"testing"
	"time"
	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
)

func TestDramaLiveContentPartialJSON(t *testing.T) {
	items := dramaLiveItems("```json\n" + `{"characters":[{"name":"甲","appearance":"蓝衣，纹样是 } 与 \\\""},{"name":"乙","appearance":"未完`)
	if len(items) != 1 || items[0].Title != "甲" {
		t.Fatalf("only complete assets should be visible: %+v", items)
	}
	items = dramaLiveItems(`{"shots":[{"scene":"街道","action":"开门","dialogue":"你好"}],"episode":{"synopsis":"未完`)
	if len(items) != 1 || items[0].Kind != "shots" || items[0].Text != "开门\n你好" {
		t.Fatalf("partial trailing field lost a complete shot: %+v", items)
	}
	if got := dramaLiveItems(`{"characters":[{"name":"<script>"`); len(got) != 0 {
		t.Fatal("unfinished object published")
	}
}

func TestDramaLiveContentAndStoryboardPreserveData(t *testing.T) {
	s, fake := newDramaTestService(t)
	summary := createTestDramaWithMedia(t, s, DramaReviewAuto, DramaMediaManual)
	id := summary.Project.ID
	runDramaTicks(t, s, id, 12)
	seedReadyDramaAssetImages(t, s, fake, id)
	project, prod, err := s.dramaForUser("usr-drama", id)
	if err != nil {
		t.Fatal(err)
	}
	episodes, _ := s.repo.DramaEpisodes(id)
	casts, _ := s.repo.DramaCasts(id)
	run := &dramaRun{s: s, project: project, production: prod, settings: parseDramaSettings(prod.SettingsJSON)}
	shot := production.ScriptShot{Scene: "未知布景", Characters: []string{"路过群众"}, Props: []string{"新戒指"}, Action: "推门", DurationSeconds: 5}
	if err := run.applyScriptShots(&episodes[0], []production.ScriptShot{shot}, []production.ScriptCast{{Kind: "prop", Name: "新戒指", Appearance: "金色"}}, production.ScriptEpisode{}, true); err != nil {
		t.Fatal(err)
	}
	after, _ := s.repo.DramaCasts(id)
	if len(after) != len(casts) {
		t.Fatal("storyboard created new required assets")
	}
	shots, _ := s.repo.DramaShots(episodes[0].ID)
	if len(shots) != 1 || !strings.Contains(shots[0].Action, "新戒指") || shots[0].PropIDsJSON != "[]" {
		t.Fatalf("visual detail lost or registered: %+v", shots)
	}
	state, err := loadDramaEpisodeAssets(s.repo, id, episodes[0].ID)
	if err != nil || !state.Ready {
		t.Fatalf("prepared episode blocked: %+v %v", state, err)
	}
	now := time.Now()
	task := model.Task{ID: "live-task", UserID: "usr-drama", ProjectID: id, Type: "canvas_text", Status: model.TaskStatusRunning, InputJSON: "{}", CreatedAt: now}
	if err := fake.db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	job := model.DramaJob{ID: "live-job", ProjectID: id, EpisodeID: episodes[0].ID, Kind: model.DramaJobCastExtract, Status: model.DramaJobRunning, TaskID: task.ID, CreatedAt: now, UpdatedAt: now}
	if err := s.repo.CreateDramaJobs([]model.DramaJob{job}); err != nil {
		t.Fatal(err)
	}
	waits := map[string]string{}
	if err := run.applyPromptDependencies([]model.DramaJob{{ID: "accepted-prompt", ProjectID: id, EpisodeID: episodes[0].ID, Kind: model.DramaJobSegmentPrompt, RunWhilePaused: true}}, waits); err != nil || waits["accepted-prompt"] != "" {
		t.Fatalf("late extraction still blocks prepared prompt: %v %v", waits, err)
	}
	if _, err := s.AppendTaskTextDelta("usr-drama", task.ID, `{"characters":[{"name":"预览角色","appearance":"蓝衣"},`); err != nil {
		t.Fatal(err)
	}
	var beforeTasks int64
	fake.db.Model(&model.Task{}).Count(&beforeTasks)
	for i := 0; i < 2; i++ {
		live, err := s.DramaLiveContent("usr-drama", id)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, entry := range live.Jobs {
			if entry.Job.ID == job.ID {
				found = len(entry.Items) == 1 && entry.Items[0].Title == "预览角色"
			}
		}
		if !found {
			t.Fatalf("persisted incremental output missing: %+v", live)
		}
	}
	if _, err := s.DramaLiveContent("another-user", id); err == nil {
		t.Fatal("another user read project progress")
	}
	if err := fake.db.Model(&model.DramaJob{}).Where("id = ?", job.ID).Updates(map[string]any{"status": model.DramaJobFailed, "error": "上游连接中断"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := fake.db.Model(&model.DramaEpisode{}).Where("id = ?", episodes[0].ID).Update("error", "资产提取失败").Error; err != nil {
		t.Fatal(err)
	}
	live, err := s.DramaLiveContent("usr-drama", id)
	if err != nil {
		t.Fatal(err)
	}
	foundFailed := false
	for _, entry := range live.Jobs {
		if entry.Job.ID == job.ID {
			foundFailed = entry.Job.Error == "上游连接中断" && len(entry.Items) == 1
		}
	}
	if !foundFailed {
		t.Fatal("failure cause or received preview lost")
	}
	if err := fake.db.Model(&model.DramaEpisode{}).Where("id = ?", episodes[0].ID).Update("error", "").Error; err != nil {
		t.Fatal(err)
	}
	live, err = s.DramaLiveContent("usr-drama", id)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range live.Jobs {
		if entry.Job.ID == job.ID {
			t.Fatal("resolved historical failure shown as current blocker")
		}
	}
	var afterTasks int64
	fake.db.Model(&model.Task{}).Count(&afterTasks)
	finalCasts, _ := s.repo.DramaCasts(id)
	if beforeTasks != afterTasks || len(finalCasts) != len(casts) {
		t.Fatal("reading progress dispatched work or saved provisional assets")
	}
}

func TestDramaPreparedAssetsDoNotGrowWithStoryboard(t *testing.T) {
	casts := map[string]model.DramaCast{
		"hero": {ID: "hero", Kind: "character", Name: "甲", ImageStatus: model.DramaMediaReady, ImageResourceID: "ready"},
		"ring": {ID: "ring", Kind: "prop", Name: "戒指", ImageStatus: model.DramaMediaDraft, Appearance: "普通配饰"},
	}
	lookup := func(id string) (model.DramaCast, bool) { c, ok := casts[id]; return c, ok }
	shots := []model.DramaShot{{CastIDsJSON: `["hero"]`, PropIDsJSON: `["ring"]`}}
	state, err := dramaEpisodeAssets(shots, nil, lookup, nil, `["hero"]`)
	if err != nil || !state.Ready || state.Total != 1 {
		t.Fatalf("storyboard expanded prerequisites: %+v %v", state, err)
	}
	segments := []model.DramaSegment{{ReferenceCastIDsJSON: `["ring"]`}}
	state, err = dramaEpisodeAssets(shots, segments, lookup, nil, `["hero"]`)
	if err != nil || state.Ready || len(state.Missing) != 1 || state.Missing[0].CastID != "ring" {
		t.Fatalf("explicit reference must remain required: %+v %v", state, err)
	}
	state, _ = dramaEpisodeAssets(shots, nil, lookup, nil, `["hero","ring"]`)
	if state.Ready {
		t.Fatal("prepared missing asset bypassed")
	}
	if shots[0].PropIDsJSON != `["ring"]` || casts["ring"].Name != "戒指" {
		t.Fatal("existing reference or asset mutated")
	}
}
