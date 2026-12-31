package app

import (
	"encoding/json"
	"testing"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/model"
)

func TestDramaQuoteGroupKeepsSeparateBodiesAndRevalidates(t *testing.T) {
	s, db, session, provider, input := newDramaProductionCommandFixture(t)
	if err := s.repo.CreateDramaCasts([]model.DramaCast{{ID: "second", ProjectID: "preview-project", Kind: "character", Name: "乙", Appearance: "蓝色外衣", ImageStatus: model.DramaMediaDraft}}); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.DramaEpisode{}).Where("id=?", "preview-episode-0").UpdateColumn("asset_cast_ids_json", `["preview-cast","second"]`).Error; err != nil {
		t.Fatal(err)
	}
	req := ReleaseDramaMediaCommandRequest{CommandID: "quote-set", ExpectedProductionRevision: input.ExpectedProductionRevision, DispatchPolicy: DramaDispatchSelectedOnly, ReleaseDramaMediaRequest: ReleaseDramaMediaRequest{Target: "assets", EpisodeIDs: []string{"preview-episode-0"}}, ExpectedEpisodes: []DramaEpisodeVersion{{ID: "preview-episode-0", Revision: 5}}}
	scope, err := s.studioDramaCommandScope(t.Context(), session, "1")
	if err != nil {
		t.Fatal(err)
	}
	batch, err := s.prepareStudioDramaAction(t.Context(), session, scope, "preview-project", releaseCommandPreviewRequest(req))
	if err != nil {
		t.Fatal(err)
	}
	a, b := batch.Bindings["preview-cast"], batch.Bindings["second"]
	if len(batch.Bindings) != 2 || a.BodyHash == "" || b.BodyHash == "" || a.BodyHash == b.BodyHash || a.QuotedPoints != "400" || b.QuotedPoints != "400" {
		t.Fatal("distinct native requests must retain separate execution bindings at the shared price")
	}
	v := batch.View
	if !v.Allowed || v.Pricing.QuotedPoints == nil || *v.Pricing.QuotedPoints != "800" || v.CanAdmitAllAtOnce {
		t.Fatalf("invalid sum or batch budget: %v %+v", err, v.Pricing)
	}
	if provider.quotes.Load() != 1 {
		t.Fatalf("one quote per price input, got %d", provider.quotes.Load())
	}
	req.PreviewID, err = s.encryptStudioValue(batch.Token)
	if err != nil {
		t.Fatal(err)
	}
	provider.changed.Store(true)
	if _, err = s.ReleaseStudioDramaMediaCommand(t.Context(), session, "1", "preview-project", req); err == nil || provider.quotes.Load() != 2 {
		t.Fatalf("release must recheck version: %v", err)
	}
	var jobs int64
	if err = db.Model(&model.DramaJob{}).Count(&jobs).Error; err != nil || jobs != 0 || provider.otherWrites.Load() != 0 {
		t.Fatal("stale batch wrote jobs")
	}
}

func TestDramaQuoteDoesNotRepeatUnavailableReads(t *testing.T) {
	s, _, session, provider, input := newDramaPreviewFixture(t)
	provider.transientQuotes.Store(1)
	v, err := s.PreviewStudioDramaAction(t.Context(), session, "1", "preview-project", input)
	if err == nil || v.PreviewID != "" || provider.quotes.Load() != 1 || provider.otherWrites.Load() != 0 {
		t.Fatal("failed read must not trigger a second quote, job or execution")
	}
}

func TestDramaQuoteKeyPreservesNativeParameters(t *testing.T) {
	in := platformclient.MediaPriceEstimateRequest{Model: "img", VariantID: "v", NativeRequest: json.RawMessage(`{"prompt":"one","n":1,"shape":"16:9"}`), ExpectedPriceVersion: "a", ExpectedCapabilityRevision: "b", ExpectedConnectionRevision: 1}
	key := dramaPriceInput("openai.image.generate", in)
	for _, x := range []struct {
		body string
		same bool
	}{
		{`{"n":1,"shape":"16:9","prompt":"two"}`, true},
		{`{"prompt":"one","n":2,"shape":"16:9"}`, false},
		{`{"prompt":"one","n":1,"shape":"9:16"}`, false},
		{`{"prompt":"one","n":1,"shape":"16:9","future":true}`, false},
	} {
		alt := in
		alt.NativeRequest = json.RawMessage(x.body)
		if (key == dramaPriceInput("openai.image.generate", alt)) != x.same {
			t.Fatalf("price key lost parameters: %s", x.body)
		}
	}
	alt := in
	alt.ExpectedConnectionRevision++
	if key == dramaPriceInput("openai.image.generate", alt) || key == dramaPriceInput("unknown", in) {
		t.Fatal("mixed payment contract revisions")
	}
}
