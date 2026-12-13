package app

import (
	"encoding/json"
	"slices"
	"testing"

	"yingce/backend/internal/model"
)

func TestStudioDramaAssetReleaseScopeNeverReleasesEpisodeVideo(t *testing.T) {
	for _, all := range []bool{false, true} {
		t.Run(map[bool]string{false: "episode", true: "whole-project"}[all], func(t *testing.T) {
			s, db, session, provider, input := newDramaProductionCommandFixture(t)
			if err := db.Model(&model.DramaCast{}).Where("id = ?", "preview-cast").UpdateColumn("revision", 7).Error; err != nil {
				t.Fatal(err)
			}
			for _, row := range []any{
				&model.DramaCast{ID: "other-episode-cast", ProjectID: "preview-project", Kind: "prop", Name: "别集道具", Appearance: "红色箱子", ImageStatus: model.DramaMediaDraft},
				&model.DramaCast{ID: "retained-cast", ProjectID: "preview-project", Kind: "scene", Name: "已有场景", ImageStatus: model.DramaMediaReady, ImageResourceID: "retained-image"},
				&model.Resource{ID: "retained-image", UserID: "1", Kind: "image", Status: model.ResourceStatusReady},
			} {
				if err := db.Create(row).Error; err != nil {
					t.Fatal(err)
				}
			}
			if err := db.Model(&model.DramaShot{}).Where("id = ?", "preview-shot-0").Updates(map[string]any{"cast_ids_json": `["preview-cast"]`, "scene_cast_id": "retained-cast"}).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Model(&model.DramaSegment{}).Where("id = ?", "preview-segment-0").Update("reference_cast_ids_json", "[]").Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Model(&model.DramaEpisode{}).Where("id = ?", "preview-episode-1").UpdateColumn("asset_cast_ids_json", `["other-episode-cast"]`).Error; err != nil {
				t.Fatal(err)
			}
			req := ReleaseDramaMediaCommandRequest{CommandID: "assets-only", ExpectedProductionRevision: input.ExpectedProductionRevision, DispatchPolicy: DramaDispatchSelectedOnly, ReleaseDramaMediaRequest: ReleaseDramaMediaRequest{Target: "assets"}}
			if !all {
				req.EpisodeIDs = []string{"preview-episode-0"}
				req.ExpectedEpisodes = []DramaEpisodeVersion{{ID: "preview-episode-0", Revision: 5}}
				stale := req
				stale.ExpectedEpisodes = []DramaEpisodeVersion{{ID: "preview-episode-0", Revision: 4}}
				if _, err := s.PreviewStudioDramaAction(t.Context(), session, "1", "preview-project", releaseCommandPreviewRequest(stale)); err == nil {
					t.Fatal("stale episode accepted")
				}
			}
			preview, err := s.PreviewStudioDramaAction(t.Context(), session, "1", "preview-project", releaseCommandPreviewRequest(req))
			if err != nil || !preview.Allowed || len(preview.Effects["releasesEpisodeIds"].([]string)) != 0 {
				t.Fatalf("asset preview: %+v %v", preview, err)
			}
			for _, entity := range []any{&model.Task{}, &model.DramaJob{}, &model.DramaCommand{}} {
				var count int64
				if err := db.Model(entity).Count(&count).Error; err != nil || count != 0 {
					t.Fatalf("preview wrote %T: %d %v", entity, count, err)
				}
			}
			req.PreviewID = preview.PreviewID
			receipt, err := s.ReleaseStudioDramaMediaCommand(t.Context(), session, "1", "preview-project", req)
			if err != nil {
				t.Fatal(err)
			}
			result := productionCommandResult(t, receipt)
			want := []string{"preview-cast"}
			if all {
				want = append(want, "other-episode-cast")
			}
			if len(result.JobIDs) != len(want) || result.ResumesProject {
				t.Fatalf("wrong scope: %+v", result)
			}
			for _, id := range result.JobIDs {
				job, err := s.repo.DramaJob("preview-project", id)
				if err != nil || job.Kind != model.DramaJobCastImage || !slices.Contains(want, job.CastID) {
					t.Fatalf("non-asset or unrelated job: %+v %v", job, err)
				}
				cast, err := s.repo.DramaCast("preview-project", job.CastID)
				var payload dramaRevisionPayload
				if err != nil || json.Unmarshal([]byte(job.PayloadJSON), &payload) != nil || payload.Revision != cast.Revision || payload.PreviewBinding == nil {
					t.Fatalf("asset release lost current revision/quote: %+v %v", payload, err)
				}
			}
			for _, id := range []string{"preview-episode-0", "preview-episode-1"} {
				episode, _ := s.repo.DramaEpisode("preview-project", id)
				if episode.MediaReleased || episode.Approved || episode.Revision != 5 {
					t.Fatalf("asset command altered episode: %+v", episode)
				}
			}
			retained, _ := s.repo.DramaCast("preview-project", "retained-cast")
			if retained.ImageResourceID != "retained-image" || retained.ImageStatus != model.DramaMediaReady || provider.otherWrites.Load() != 0 {
				t.Fatal("retained image or provider changed")
			}
			var tasks int64
			db.Model(&model.Task{}).Count(&tasks)
			if tasks != 0 {
				t.Fatal("test dispatched a model")
			}
			if !all && mustDramaProduction(t, s, "preview-project").AssetsReleased {
				t.Fatal("episode assets released whole-project assets")
			}
			replay, err := s.ReleaseStudioDramaMediaCommand(t.Context(), session, "1", "preview-project", req)
			if err != nil || !replay.Replayed {
				t.Fatalf("replay: %+v %v", replay, err)
			}
		})
	}
}

func TestDramaReleasePreviewUsesDispatchPolicyForScope(t *testing.T) {
	var wire DramaActionPreviewRequest
	err := json.Unmarshal([]byte(`{"operation":"media.release","target":{},"expectedProductionRevision":7,"dispatchPolicy":"selected_only","input":{"onlySelected":false,"release":{"target":"assets","episodeIds":["episode"],"expectedEpisodes":[{"id":"episode","revision":4}]}}}`), &wire)
	if err != nil {
		t.Fatal(err)
	}
	command := ReleaseDramaMediaCommandRequest{ReleaseDramaMediaRequest: wire.Input.Release.ReleaseDramaMediaRequest, ExpectedEpisodes: wire.Input.Release.ExpectedEpisodes, ExpectedProductionRevision: wire.ExpectedProductionRevision, DispatchPolicy: wire.DispatchPolicy}
	reconstructed := releaseCommandPreviewRequest(command)
	if dramaPreviewHash(wire) != dramaPreviewHash(reconstructed) {
		t.Fatal("UI release intent differs from command-side preview")
	}
	wire.Input.OnlySelected = true
	if dramaPreviewHash(wire) == dramaPreviewHash(reconstructed) {
		t.Fatal("unexpected generation-only flag must not be silently ignored")
	}
}

func TestStudioDramaReleasePreviewIsReadOnlyAndBindsQuotedJob(t *testing.T) {
	s, db, session, provider, input := newDramaProductionCommandFixture(t)
	req := ReleaseDramaMediaCommandRequest{CommandID: "release-quoted", ExpectedProductionRevision: input.ExpectedProductionRevision, ExpectedEpisodes: []DramaEpisodeVersion{{ID: "preview-episode-0", Revision: 5}}, DispatchPolicy: DramaDispatchSelectedOnly, ReleaseDramaMediaRequest: ReleaseDramaMediaRequest{Target: "episodes", EpisodeIDs: []string{"preview-episode-0"}}}
	before, _ := s.repo.StudioExecution("1", "preview-project")
	preview, err := s.PreviewStudioDramaAction(t.Context(), session, "1", "preview-project", releaseCommandPreviewRequest(req))
	if err != nil || !preview.Allowed || preview.Pricing.State != "available" || preview.Pricing.QuotedPoints == nil || *preview.Pricing.QuotedPoints != "400" {
		t.Fatalf("preview=%+v %v", preview, err)
	}
	var commands, tasks, jobs int64
	db.Model(&model.DramaCommand{}).Count(&commands)
	db.Model(&model.Task{}).Count(&tasks)
	db.Model(&model.DramaJob{}).Count(&jobs)
	root, _ := s.repo.StudioExecution("1", "preview-project")
	episode, _ := s.repo.DramaEpisode("preview-project", "preview-episode-0")
	if commands != 0 || tasks != 0 || jobs != 0 || episode.MediaReleased || root.EnvelopeEncrypted != before.EnvelopeEncrypted || provider.otherWrites.Load() != 0 {
		t.Fatal("preview wrote business or execution state")
	}
	req.PreviewID = preview.PreviewID
	receipt, err := s.ReleaseStudioDramaMediaCommand(t.Context(), session, "1", "preview-project", req)
	if err != nil {
		t.Fatal(err)
	}
	result := productionCommandResult(t, receipt)
	if len(result.JobIDs) != 1 {
		t.Fatalf("jobs=%+v", result)
	}
	job, _ := s.repo.DramaJob("preview-project", result.JobIDs[0])
	var payload dramaRevisionPayload
	if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil || payload.PreviewBinding == nil || payload.PreviewBinding.QuotedPoints != "400" {
		t.Fatalf("worker lost quote binding: %+v %v", payload, err)
	}
	provider.changed.Store(true)
	replay, err := s.ReleaseStudioDramaMediaCommand(t.Context(), session, "1", "preview-project", req)
	if err != nil || !replay.Replayed {
		t.Fatalf("accepted receipt re-quoted: %+v %v", replay, err)
	}
}

func TestStudioDramaReleasePreviewRejectsWholeProjectResume(t *testing.T) {
	s, db, session, _, input := newDramaProductionCommandFixture(t)
	req := ReleaseDramaMediaCommandRequest{ExpectedProductionRevision: input.ExpectedProductionRevision, DispatchPolicy: DramaDispatchResumeProject, ReleaseDramaMediaRequest: ReleaseDramaMediaRequest{Target: "all"}}
	preview, err := s.PreviewStudioDramaAction(t.Context(), session, "1", "preview-project", releaseCommandPreviewRequest(req))
	if err == nil && preview.Allowed {
		t.Fatalf("retired whole-project resume accepted: %+v", preview)
	}
	var jobs int64
	db.Model(&model.DramaJob{}).Count(&jobs)
	if jobs != 0 || mustDramaProduction(t, s, "preview-project").Status != model.DramaStatusWaiting {
		t.Fatal("all preview resumed work")
	}
}

func TestStudioDramaReleasePreviewRejectsChangedQuoteOrScope(t *testing.T) {
	for _, mode := range []string{"price", "source", "missing"} {
		t.Run(mode, func(t *testing.T) {
			s, db, session, provider, input := newDramaProductionCommandFixture(t)
			req := ReleaseDramaMediaCommandRequest{CommandID: "release-stale", ExpectedProductionRevision: input.ExpectedProductionRevision, ExpectedEpisodes: []DramaEpisodeVersion{{ID: "preview-episode-0", Revision: 5}}, DispatchPolicy: DramaDispatchSelectedOnly, ReleaseDramaMediaRequest: ReleaseDramaMediaRequest{Target: "episodes", EpisodeIDs: []string{"preview-episode-0"}}}
			prepareReleaseCommandPreview(t, s, session, &req)
			switch mode {
			case "price":
				provider.changed.Store(true)
			case "source":
				db.Model(&model.DramaShot{}).Where("id = ?", "preview-shot-0").UpdateColumn("action", "新的动作输入")
			case "missing":
				req.PreviewID = ""
			}
			_, err := s.ReleaseStudioDramaMediaCommand(t.Context(), session, "1", "preview-project", req)
			assertDramaCommandReason(t, err, "drama_preview_stale")
			if err.(*AppError).Details["admitted"] != false {
				t.Fatal("release rejected without durable receipt")
			}
			var jobs int64
			db.Model(&model.DramaJob{}).Count(&jobs)
			episode, _ := s.repo.DramaEpisode("preview-project", "preview-episode-0")
			if jobs != 0 || episode.MediaReleased {
				t.Fatal("stale release mutated scope")
			}
		})
	}
}
