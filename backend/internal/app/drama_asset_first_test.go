package app

import (
	"testing"
	"yingce/backend/internal/model"
)

// PostgreSQL 隔离 schema + 原任务执行夹具；不会连接真实模型或消耗积分。
func TestDramaAssetFirstStepAndAutomatic(t *testing.T) {
	t.Run("step scopes storyboard and prompts while paused", func(t *testing.T) {
		s, fake := newDramaTestService(t)
		summary := createTestDramaWithMedia(t, s, DramaReviewAuto, DramaMediaManual)
		id := summary.Project.ID
		runDramaTicks(t, s, id, 12)
		episodes, err := s.repo.DramaEpisodes(id)
		if err != nil || len(episodes) != 2 {
			t.Fatalf("episodes: %v %v", episodes, err)
		}
		for _, e := range episodes {
			if e.Stage != model.DramaEpisodeAssets || e.AssetCastIDsJSON == "" || e.ShotCount != 0 {
				t.Fatalf("assets must precede storyboard: %+v", e)
			}
		}
		if fake.byKind["script"]+fake.byKind["image"]+fake.byKind["video"] != 0 {
			t.Fatalf("step advanced without action: %v", fake.byKind)
		}
		p, _ := s.repo.DramaProduction(id)
		if _, err := prepareDramaReleasedScope(s.repo, p, []string{episodes[0].ID}, dramaReleaseOptions{StoryboardsOnly: true}); err == nil {
			t.Fatal("storyboard accepted missing assets")
		}
		plan, err := prepareDramaReleasedScope(s.repo, p, []string{episodes[0].ID}, dramaReleaseOptions{AssetsOnly: true})
		if err != nil || len(plan.QueueCastIDs) != 6 {
			t.Fatalf("assets scope before shots: %+v %v", plan, err)
		}
		seedReadyDramaAssetImages(t, s, fake, id)
		if err := s.repo.UpdateDramaProduction(id, map[string]any{"status": model.DramaStatusWaiting}); err != nil {
			t.Fatal(err)
		}
		p, _ = s.repo.DramaProduction(id)
		plan, err = prepareDramaReleasedScope(s.repo, p, []string{episodes[0].ID}, dramaReleaseOptions{StoryboardsOnly: true, Paused: true})
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := applyDramaReleasedScope(s.repo, p, plan); err != nil {
			t.Fatal(err)
		}
		runDramaTicks(t, s, id, 12)
		first, _ := s.repo.DramaEpisode(id, episodes[0].ID)
		second, _ := s.repo.DramaEpisode(id, episodes[1].ID)
		segments, _ := s.repo.DramaSegments(first.ID)
		if first.Stage != model.DramaEpisodeReview || first.ShotCount != 2 || len(segments) == 0 || second.ShotCount != 0 {
			t.Fatalf("selected completion: first=%+v second=%+v segments=%+v jobs=%v", first, second, segments, fake.byKind)
		}
		for _, segment := range segments {
			if !dramaPromptReady(segment) {
				t.Fatalf("prompt unfinished: %+v", segment)
			}
		}
		if fake.byKind["video"]+fake.byKind["image"] != 0 {
			t.Fatalf("text action submitted media: %v", fake.byKind)
		}
		plan, err = prepareDramaReleasedScope(s.repo, p, []string{first.ID}, dramaReleaseOptions{StoryboardsOnly: true, Paused: true})
		if err != nil || len(plan.Jobs) != 0 {
			t.Fatalf("existing storyboard must survive: %+v %v", plan, err)
		}
		// 分步视频完成后进入整理成片，不再依赖 MediaReleased/Approved 门禁。
		plan, err = prepareDramaReleasedScope(s.repo, p, []string{first.ID}, dramaReleaseOptions{Paused: true})
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := applyDramaReleasedScope(s.repo, p, plan); err != nil {
			t.Fatal(err)
		}
		runDramaTicks(t, s, id, 12)
		first, _ = s.repo.DramaEpisode(id, first.ID)
		second, _ = s.repo.DramaEpisode(id, second.ID)
		state, err := s.DramaSummary("usr-drama", id)
		if err != nil {
			t.Fatal(err)
		}
		if state.Episodes[0].NextAction.Action != DramaNextActionEditFinal || second.ShotCount != 0 {
			t.Fatalf("step completion: %+v %+v", first, second)
		}
	})
	t.Run("automatic respects prepared assets", func(t *testing.T) {
		s, fake := newDramaTestService(t)
		summary := createTestDramaWithMedia(t, s, DramaReviewAuto, DramaMediaAuto)
		for i := 0; i < 30; i++ {
			before := fake.byKind["script"]
			runDramaTicks(t, s, summary.Project.ID, 1)
			if fake.byKind["script"] > before {
				episodes, _ := s.repo.DramaEpisodes(summary.Project.ID)
				for _, e := range episodes {
					if e.Stage == model.DramaEpisodeScript {
						state, err := loadDramaEpisodeAssets(s.repo, summary.Project.ID, e.ID)
						if err != nil || !state.Ready || e.AssetCastIDsJSON == "" {
							t.Fatalf("script preceded assets: %+v %v", state, err)
						}
					}
				}
			}
		}
		if fake.byKind["episode_assets"] != 2 || fake.byKind["script"] != 2 || fake.byKind["segment_prompt"] == 0 || fake.byKind["video"] == 0 {
			t.Fatalf("pipeline did not complete: %v", fake.byKind)
		}
	})
}
