package app

import (
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestStudioDramaCastPreviewIgnoresUnrelatedAssetProgress(t *testing.T) {
	for _, late := range []bool{false, true} {
		name := "before_submission"
		if late {
			name = "during_admission"
		}
		t.Run(name, func(t *testing.T) {
			s, db, session, provider, req := newDramaPreviewFixture(t)
			other := model.DramaCast{ID: "unrelated-progress", ProjectID: "preview-project", Kind: "prop", Name: "tool", Appearance: "metal", Revision: 1, ImageStatus: model.DramaMediaRunning}
			if err := s.repo.CreateDramaCasts([]model.DramaCast{other}); err != nil {
				t.Fatal(err)
			}
			preview, err := s.PreviewStudioDramaAction(t.Context(), session, "1", "preview-project", req)
			if err != nil || !preview.Allowed {
				t.Fatalf("preview allowed=%v err=%v", preview.Allowed, err)
			}
			update := func() {
				if err := db.Model(&model.DramaCast{}).Where("id = ?", other.ID).Updates(map[string]any{"image_status": model.DramaMediaReady, "revision": 2, "updated_at": time.Now()}).Error; err != nil {
					t.Fatal(err)
				}
			}
			if late {
				provider.afterBalance.Store(update)
			} else {
				update()
				refreshed, err := s.PreviewStudioDramaAction(t.Context(), session, "1", "preview-project", req)
				if err != nil || !refreshed.Allowed || refreshed.Pricing.QuotedPoints == nil || *refreshed.Pricing.QuotedPoints != *preview.Pricing.QuotedPoints {
					t.Fatalf("unrelated progress changed preview availability: %v", err)
				}
			}
			receipt, err := s.ExecutePreviewedDramaAction(t.Context(), session, "1", "preview-project", ExecuteDramaActionRequest{DramaActionPreviewRequest: req, CommandID: "asset-progress-quote", PreviewID: preview.PreviewID})
			if err != nil || receipt.State != model.DramaCommandAccepted {
				t.Fatalf("unchanged selected asset rejected: state=%s err=%v", receipt.State, err)
			}
			var jobs []model.DramaJob
			if err := db.Find(&jobs).Error; err != nil || len(jobs) != 1 || jobs[0].CastID != req.Target.CastID {
				t.Fatalf("selected scope changed: jobs=%d err=%v", len(jobs), err)
			}
			if provider.otherWrites.Load() != 0 {
				t.Fatal("preview test submitted a provider request")
			}
		})
	}
}
