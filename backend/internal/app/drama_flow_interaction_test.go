package app

import (
	"testing"
	"yingce/backend/internal/model"
)

func TestDramaFlowInteraction(t *testing.T) {
	t.Run("step preparation does not require future media models", func(t *testing.T) {
		f := newFullDramaFixture(t)
		req := f.draft(t, DramaMediaManual, DramaReviewEvery)
		req.Settings.Models.Image, req.Settings.Models.Video = DramaModelChoice{}, DramaModelChoice{}
		req.Settings.VideoResolution = "future-unconfigured"
		saved, err := f.s.SaveStudioDramaDraftCommand(t.Context(), f.session, "1", "", req)
		if err != nil {
			t.Fatal("draft", err)
		}
		req.CommandID, req.Start, req.Draft, req.ExpectedRevision = "step-without-media", true, nil, &saved.Production.Revision
		started, err := f.s.StartStudioDramaCommand(t.Context(), f.session, "1", saved.Project.ID, req)
		if err != nil {
			t.Fatal("text preparation", err)
		}
		if started.Production.Status != model.DramaStatusRunning {
			t.Fatalf("not started: %+v", started.Production)
		}
		if f.provider.modelTotal() != 0 {
			t.Fatal("unexpected model execution")
		}
	})
	t.Run("phase follows real prerequisites despite old approval flags", func(t *testing.T) {
		p := DramaProductionView{Status: model.DramaStatusWaiting, Settings: DramaSettings{MediaMode: DramaMediaManual}}
		e := DramaEpisodeRow{ID: "ep", Number: 2, Stage: model.DramaEpisodeReview, RewriteReviewRequired: true,
			AssetReadiness: DramaEpisodeAssetReadiness{Missing: []DramaEpisodeAssetIssue{{CastID: "cast", Name: "角色", Status: "failed"}}},
			Stats:          DramaEpisodeStats{Segments: 2, PromptReady: 2}}
		if a := dramaEpisodeNextAction(p, e, nil, nil); a.Action != DramaNextActionPrepareAssets || a.NextEpisodeID != "ep" {
			t.Fatalf("asset first: %+v", a)
		}
		e.AssetReadiness = DramaEpisodeAssetReadiness{Ready: true}
		if a := dramaEpisodeNextAction(p, e, nil, nil); a.Action != DramaNextActionReleaseMedia || a.RequiresConfirmation {
			t.Fatalf("old approval gate: %+v", a)
		}
		e.Stats.VideoReady = 2
		if a := dramaEpisodeNextAction(p, e, nil, nil); a.Action != DramaNextActionEditFinal {
			t.Fatalf("final: %+v", a)
		}
		e.Error = "failed writing"
		if a := dramaEpisodeNextAction(p, e, nil, nil); a.Action != DramaNextActionRetryFailed {
			t.Fatalf("false progress: %+v", a)
		}
		e.Error = ""
		jobs := []model.DramaJob{{EpisodeID: "ep", Status: model.DramaJobQueued}}
		if a := dramaEpisodeNextAction(p, e, jobs, nil); a.Action == DramaNextActionWait {
			t.Fatalf("paused queue reported running: %+v", a)
		}
		jobs[0].RunWhilePaused = true
		if a := dramaEpisodeNextAction(p, e, jobs, nil); a.Action != DramaNextActionWait {
			t.Fatalf("explicit job missing: %+v", a)
		}
	})
	t.Run("explicit auto fixes scope and manual finishes accepted jobs", func(t *testing.T) {
		s, _, session, provider, input := newDramaProductionCommandFixture(t)
		req := SetDramaModeCommandRequest{CommandID: "auto-episode", ExpectedProductionRevision: input.ExpectedProductionRevision, DispatchPolicy: DramaDispatchSelectedOnly, Mode: DramaMediaAuto, EpisodeIDs: []string{"preview-episode-1"}, ExpectedEpisodes: []DramaEpisodeVersion{{ID: "preview-episode-1", Revision: 5}}}
		if _, err := s.SetStudioDramaModeCommand(t.Context(), session, "1", "preview-project", req); err != nil {
			t.Fatal(err)
		}
		p := mustDramaProduction(t, s, "preview-project")
		settings := parseDramaSettings(p.SettingsJSON)
		if !settings.automatesEpisode("preview-episode-1") || settings.automatesEpisode("preview-episode-0") || p.Status != model.DramaStatusRunning {
			t.Fatalf("wrong scope %+v %+v", p, settings)
		}
		if _, err := s.SetStudioDramaModeCommand(t.Context(), session, "1", "preview-project", req); err != nil {
			t.Fatal("replay", err)
		}
		req = SetDramaModeCommandRequest{CommandID: "step-pause", ExpectedProductionRevision: &p.Revision, Mode: DramaMediaManual, DispatchPolicy: DramaDispatchSelectedOnly}
		if _, err := s.SetStudioDramaModeCommand(t.Context(), session, "1", "preview-project", req); err != nil {
			t.Fatal(err)
		}
		p = mustDramaProduction(t, s, "preview-project")
		if p.Status != model.DramaStatusWaiting || parseDramaSettings(p.SettingsJSON).MediaMode != DramaMediaManual {
			t.Fatalf("pause: %+v", p)
		}
		if provider.otherWrites.Load() != 0 {
			t.Fatal("unexpected provider execution")
		}
	})
	t.Run("asset batch retries failure and explains locked and missing descriptions", func(t *testing.T) {
		s, db, _, _, _ := newDramaProductionCommandFixture(t)
		for _, cast := range []model.DramaCast{
			{ID: "failed", ProjectID: "preview-project", Kind: "scene", Name: "车站", Description: "夜晚车站", ImageStatus: model.DramaMediaFailed},
			{ID: "locked", ProjectID: "preview-project", Kind: "prop", Name: "手机", Description: "黑色手机", Locked: true},
			{ID: "empty", ProjectID: "preview-project", Kind: "prop", Name: "雨伞"},
		} {
			if err := s.repo.CreateDramaCasts([]model.DramaCast{cast}); err != nil {
				t.Fatal(err)
			}
		}
		if err := db.Model(&model.DramaEpisode{}).Where("id = ?", "preview-episode-1").Update("asset_cast_ids_json", `["failed","locked","empty"]`).Error; err != nil {
			t.Fatal(err)
		}
		p := mustDramaProduction(t, s, "preview-project")
		automatic, err := prepareDramaReleasedScope(s.repo, p, []string{"preview-episode-1"}, dramaReleaseOptions{AssetsOnly: true})
		if err != nil {
			t.Fatal(err)
		}
		if len(automatic.QueueCastIDs) != 0 {
			t.Fatalf("automatic retried failure: %+v", automatic)
		}
		plan, err := prepareDramaReleasedScope(s.repo, p, []string{"preview-episode-1"}, dramaReleaseOptions{AssetsOnly: true, Paused: true, RetryFailed: true})
		if err != nil {
			t.Fatal(err)
		}
		if len(plan.QueueCastIDs) != 1 || plan.QueueCastIDs[0] != "failed" {
			t.Fatalf("batch scope: %+v", plan)
		}
		reasons := map[string]bool{}
		for _, item := range plan.Skipped {
			reasons[item.Reason] = true
		}
		if !reasons["asset_locked"] || !reasons["asset_description_missing"] {
			t.Fatalf("missing recovery: %+v", plan.Skipped)
		}
		if _, _, err := applyDramaReleasedScope(s.repo, p, plan); err != nil {
			t.Fatal(err)
		}
		var tasks int64
		if err := db.Model(&model.Task{}).Count(&tasks).Error; err != nil || tasks != 0 {
			t.Fatalf("unexpected task: %d %v", tasks, err)
		}
	})
}
