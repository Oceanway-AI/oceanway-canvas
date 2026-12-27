package app

import (
	"encoding/json"
	"sync"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/platformintegration"
)

func TestStudioDramaCastBatchPreviewReportsPartialAndReplaysOriginalScope(t *testing.T) {
	s, db, session, provider, input := newDramaProductionCommandFixture(t)
	if err := db.Model(&model.DramaCast{}).Where("id = ?", "preview-cast").UpdateColumn("locked", true).Error; err != nil {
		t.Fatal(err)
	}
	casts := []model.DramaCast{
		{ID: "base", ProjectID: "preview-project", Kind: "character", Name: "甲", Appearance: "灰衣", ImageStatus: model.DramaMediaReady, ImageResourceID: "old-base", Revision: 2},
		{ID: "look", ProjectID: "preview-project", Kind: "character", Name: "甲", ParentID: "base", LookName: "旅途", Appearance: "黑外套", ImageStatus: model.DramaMediaReady, ImageResourceID: "old-look", Revision: 3},
		{ID: "missing", ProjectID: "preview-project", Kind: "character", Name: "乙", Revision: 1},
		{ID: "other-prop", ProjectID: "preview-project", Kind: "prop", Name: "手杖", Appearance: "木质", Revision: 1},
	}
	if err := s.repo.CreateDramaCasts(casts); err != nil {
		t.Fatal(err)
	}
	root, _ := s.repo.StudioExecution("1", "preview-project")
	var authority studioDramaAuthority
	if err := s.decryptStudioValue(root.EnvelopeEncrypted, &authority); err != nil {
		t.Fatal(err)
	}
	media := authority.Media["image-model"]
	for i := range media.Variants {
		media.Variants[i].NativeRequest.References = []platformintegration.NativeReferenceSlot{{ID: "image", Role: "reference_image", Transport: "asset_uri", Pointer: "/image"}}
	}
	authority.Media["image-model"] = media
	encrypted, err := s.encryptStudioValue(authority)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.StudioExecution{}).Where("task_id = ?", "preview-project").UpdateColumn("envelope_encrypted", encrypted).Error; err != nil {
		t.Fatal(err)
	}
	req := RegenerateDramaCastsCommandRequest{CommandID: "cast-batch", ExpectedProductionRevision: input.ExpectedProductionRevision, RegenerateDramaCastsRequest: RegenerateDramaCastsRequest{Kind: "character", DispatchPolicy: DramaDispatchSelectedOnly}}
	preview, err := s.PreviewStudioDramaAction(t.Context(), session, "1", "preview-project", castBatchCommandPreviewRequest(req))
	if err != nil || !preview.Allowed || preview.Pricing.State != "partial" || preview.Pricing.QuotedPoints != nil || preview.Effects["quotedSubtotalPoints"] != "400" {
		t.Fatalf("preview=%+v %v", preview, err)
	}
	if len(preview.Effects["skipped"].([]DramaActionDependency)) != 1 || len(preview.Effects["failed"].([]DramaActionDependency)) != 1 {
		t.Fatalf("mixed results hidden: %+v", preview.Effects)
	}
	var jobs int64
	db.Model(&model.DramaJob{}).Count(&jobs)
	if jobs != 0 {
		t.Fatal("preview queued models")
	}
	req.PreviewID = preview.PreviewID
	var group sync.WaitGroup
	results := make([]DramaCommandReceipt, 3)
	errs := make([]error, 3)
	start := make(chan struct{})
	for i := range results {
		group.Add(1)
		go func() {
			defer group.Done()
			<-start
			results[i], errs[i] = s.RegenerateStudioDramaCastsCommand(t.Context(), session, "1", "preview-project", req)
		}()
	}
	close(start)
	group.Wait()
	for i, receipt := range results {
		if errs[i] != nil {
			t.Fatalf("batch%d %v", i, errs[i])
		}
		result := productionCommandResult(t, receipt)
		if len(result.JobIDs) != 2 || len(result.CastIDs) != 2 || len(result.Skipped) != 1 || len(result.Failed) != 1 {
			t.Fatalf("result=%+v", result)
		}
	}
	queued, _ := s.repo.DramaJobsByStatus("preview-project", model.DramaJobQueued)
	if len(queued) != 2 {
		t.Fatalf("queue=%+v", queued)
	}
	for _, job := range queued {
		if !job.RunWhilePaused || job.Kind != model.DramaJobCastImage {
			t.Fatalf("escaped batch: %+v", job)
		}
		cast, err := s.repo.DramaCast("preview-project", job.CastID)
		var payload dramaRevisionPayload
		if err != nil || json.Unmarshal([]byte(job.PayloadJSON), &payload) != nil || payload.Revision != cast.Revision || payload.PreviewBinding == nil && job.CastID == "base" {
			t.Fatalf("batch lost queued revision/quote: %+v %v", payload, err)
		}
	}
	base, _ := s.repo.DramaCast("preview-project", "base")
	look, _ := s.repo.DramaCast("preview-project", "look")
	other, _ := s.repo.DramaCast("preview-project", "other-prop")
	if base.ImageResourceID != "old-base" || look.ImageResourceID != "old-look" || other.Revision != 1 || other.ImageStatus != "" || provider.otherWrites.Load() != 0 {
		t.Fatal("batch overwrote media/other category or submitted a model")
	}
	provider.changed.Store(true)
	replay, err := s.RegenerateStudioDramaCastsCommand(t.Context(), session, "1", "preview-project", req)
	if err != nil || !replay.Replayed {
		t.Fatalf("accepted batch re-quoted: %+v %v", replay, err)
	}
}

func TestStudioDramaCastBatchRestyleNamesAffectedSegmentsAndKeepsManualDraft(t *testing.T) {
	s, db, session, _, input := newDramaProductionCommandFixture(t)
	if err := db.Model(&model.DramaShot{}).Where("id = ?", "preview-shot-0").UpdateColumn("cast_ids_json", `["preview-cast"]`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.DramaSegment{}).Where("id = ?", "preview-segment-0").Updates(map[string]any{"video_status": model.DramaMediaReady, "video_resource_id": "old-video", "video_prompt_override": "保留导演手稿"}).Error; err != nil {
		t.Fatal(err)
	}
	req := RegenerateDramaCastsCommandRequest{CommandID: "restyle-batch", ExpectedProductionRevision: input.ExpectedProductionRevision, RegenerateDramaCastsRequest: RegenerateDramaCastsRequest{Kind: "character", RestyleSegments: true, DispatchPolicy: DramaDispatchSelectedOnly}}
	preview, err := s.PreviewStudioDramaAction(t.Context(), session, "1", "preview-project", castBatchCommandPreviewRequest(req))
	if err != nil || !preview.Allowed {
		t.Fatalf("preview=%+v %v", preview, err)
	}
	affected := preview.Effects["marksStale"].([]DramaActionSegmentVersion)
	if len(affected) != 1 || affected[0].ID != "preview-segment-0" {
		t.Fatalf("impact=%+v", affected)
	}
	req.PreviewID = preview.PreviewID
	receipt, err := s.RegenerateStudioDramaCastsCommand(t.Context(), session, "1", "preview-project", req)
	if err != nil {
		t.Fatal(err)
	}
	result := productionCommandResult(t, receipt)
	segment, _ := s.repo.DramaSegment("preview-project", "preview-segment-0")
	if len(result.AffectedSegments) != 1 || segment.VideoResourceID != "old-video" || segment.VideoPromptOverride != "保留导演手稿" || segment.VideoStatus != model.DramaMediaStale {
		t.Fatalf("restyle=%+v %+v", result, segment)
	}
}

func TestStudioDramaCastBatchRejectsNewAssetOutsideConfirmedScope(t *testing.T) {
	s, db, session, _, input := newDramaProductionCommandFixture(t)
	req := RegenerateDramaCastsCommandRequest{CommandID: "original-batch", ExpectedProductionRevision: input.ExpectedProductionRevision, RegenerateDramaCastsRequest: RegenerateDramaCastsRequest{Kind: "character", DispatchPolicy: DramaDispatchSelectedOnly}}
	preview, err := s.PreviewStudioDramaAction(t.Context(), session, "1", "preview-project", castBatchCommandPreviewRequest(req))
	if err != nil {
		t.Fatal(err)
	}
	req.PreviewID = preview.PreviewID
	if err := s.repo.CreateDramaCasts([]model.DramaCast{{ID: "late-cast", ProjectID: "preview-project", Kind: "character", Name: "新人物", Appearance: "灰衣"}}); err != nil {
		t.Fatal(err)
	}
	_, err = s.RegenerateStudioDramaCastsCommand(t.Context(), session, "1", "preview-project", req)
	assertDramaCommandReason(t, err, "drama_preview_stale")
	var jobs int64
	db.Model(&model.DramaJob{}).Count(&jobs)
	if jobs != 0 {
		t.Fatal("batch silently expanded")
	}
}
