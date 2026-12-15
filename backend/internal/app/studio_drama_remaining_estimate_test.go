package app

import (
	"encoding/json"
	"math/big"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
	"yingce/backend/internal/repository"
)

func TestDramaRemainingScope(t *testing.T) {
	def := DramaModelChoice{ChannelID: StudioPlatformChannelID, ModelKey: "default"}
	p := DramaProductionView{Settings: (DramaSettings{Models: DramaModels{Video: def, Image: def, Text: def}}).normalized()}
	p.Settings.Storyboard.SegmentMode = "fixed"
	p.Settings.Storyboard.SegmentSeconds = 8
	missing := DramaEpisodeAssetReadiness{Missing: []DramaEpisodeAssetIssue{
		{CastID: "main", Kind: "character"}, {CastID: "look2", Kind: "character"}, {CastID: "busy", Kind: "scene"}, {CastID: "locked", Kind: "prop", Status: "locked"},
	}}
	assets := map[string]DramaEpisodeAssetReadiness{"a": missing, "b": missing}
	state := &repository.DramaVideoWaitState{
		Shots: []model.DramaShot{{SegmentIndex: 0, DurationMs: 4400}, {SegmentIndex: 0, DurationMs: 2000}, {SegmentIndex: 1, DurationMs: 4000}},
		Segments: []model.DramaSegment{
			{ID: "a", SegmentIndex: 0, PromptStatus: "failed"},
			{ID: "b", SegmentIndex: 1, VideoModelJSON: `{"channelId":"oceanway-platform","modelKey":"other"}`},
			{ID: "c", SegmentIndex: 2, VideoResourceID: "old", VideoStatus: model.DramaMediaStale},
			{ID: "d", SegmentIndex: 3, VideoStatus: model.DramaMediaQueued},
		},
	}
	states := map[string]*repository.DramaVideoWaitState{"a": state, "b": {}}
	jobs := []model.DramaJob{{Kind: model.DramaJobCastImage, CastID: "busy", Status: model.DramaJobRunning}, {Kind: model.DramaJobSegmentPrompt, ShotID: "b", Status: model.DramaJobQueued, RunWhilePaused: true}}
	work := dramaRemainingWork(p, states, assets, jobs)
	if work.Images != 2 || work.Prompts != 1 || work.InProgress != 3 || work.Videos != 2 || work.Unresolved != 1 || work.UnplannedEpisodes != 1 {
		t.Fatalf("scope: %+v", work)
	}
	profile := dramaVideoProfile{Durations: production.DurationOptions{Values: []int{4, 8, 12}}}
	lines, err := work.lines(p.Settings, map[string]dramaVideoProfile{"default": profile, "other": profile})
	if err != nil || len(lines) != 4 || lines[0].count != 2 || lines[3].choice.ModelKey != "other" || work.Seconds != 16 {
		t.Fatalf("lines: %+v seconds=%d %v", lines, work.Seconds, err)
	}
	if work.Version != dramaRemainingWork(p, states, assets, jobs).Version {
		t.Fatal("unstable work version")
	}
	state.Segments[1].VideoModelJSON = ""
	if work.Version == dramaRemainingWork(p, states, assets, jobs).Version {
		t.Fatal("changed segment model reused old estimate")
	}
	state.Shots[0].DurationMs = 15000
	if _, err := dramaRemainingWork(p, states, assets, jobs).lines(p.Settings, map[string]dramaVideoProfile{"default": profile}); err == nil {
		t.Fatal("oversized segment silently priced")
	}
}

func TestDramaEstimateConcurrentSamples(t *testing.T) {
	p := newDramaEstimatePrices()
	var calls atomic.Int64
	read := func() (*big.Rat, error) { calls.Add(1); return big.NewRat(21, 10), nil }
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Go(func() {
			n, err := p.unit(t.Context(), "same", read)
			if err != nil || n.RatString() != "21/10" {
				t.Errorf("amount %v err %v", n, err)
				return
			}
			n.SetInt64(99)
		})
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("issued %d price reads", calls.Load())
	}
	p.units["same"] = dramaUnitPrice{amount: big.NewRat(0, 1), expires: time.Now().Add(-time.Second)}
	_, _ = p.unit(t.Context(), "same", read)
	_, _ = p.unit(t.Context(), "newversion", read)
	_, _ = newDramaEstimatePrices().unit(t.Context(), "same", read)
	if calls.Load() != 4 {
		t.Fatal("expired or unrelated pricing shared")
	}
}

func TestDramaRemainingAndFormalQuoteReadOnly(t *testing.T) {
	video := studioNativeFixtureModel(t, "modelark.video")
	video.ModelName = "video-model"
	var profile map[string]any
	if err := json.Unmarshal([]byte(strings.ReplaceAll(string(video.MediaGenerationProfile), "image-model", video.ModelName)), &profile); err != nil {
		t.Fatal(err)
	}
	profile["variants"].([]any)[0].(map[string]any)["media_generation_v1"] = true
	video.MediaGenerationProfile, _ = json.Marshal(profile)
	s, db, session, provider, _ := newDramaPreviewFixture(t, video)
	const project = "preview-project"
	summary, err := s.DramaSummary("1", project)
	if err != nil {
		t.Fatal(err)
	}
	plan := summary.Production.RemainingEstimate
	if plan == nil || plan.Videos != 2 || plan.Prompts != 0 || provider.quotes.Load() != 0 {
		t.Fatalf("local plan %+v", plan)
	}
	for i := 0; i < 2; i++ {
		got, _, err := s.StudioDramaRemainingEstimate(t.Context(), session, "1", project, plan.Version)
		if err != nil || got.Breakdown == nil || got.Seconds != 8 || got.Breakdown.Total != "800" {
			t.Fatalf("read %d: %+v %v", i, got, err)
		}
	}
	if got := s.agentDramaRemainingEstimate("1", project, plan); got.Breakdown == nil || got.Breakdown.Total != "800" {
		t.Fatalf("agent: %+v", got)
	}
	if s.agentDramaRemainingEstimate("2", project, plan).Breakdown != nil || s.agentDramaRemainingEstimate("1", "different", plan).Breakdown != nil {
		t.Fatal("cross-account or project leak")
	}
	if _, _, err = s.StudioDramaRemainingEstimate(t.Context(), session, "1", project, "obsolete"); err == nil {
		t.Fatal("stale plan accepted")
	}
	if provider.quotes.Load() != 1 {
		t.Fatalf("identical sample requested %d times", provider.quotes.Load())
	}
	p, e := int64(3), int64(5)
	req := DramaActionPreviewRequest{Operation: "segment.generate", Target: DramaActionTarget{EpisodeID: "preview-episode-0", Segments: []int{0}}, Input: DramaActionPreviewInput{OnlySelected: true}, ExpectedProductionRevision: &p, ExpectedEpisodeRevision: &e, ExpectedSegments: []DramaActionSegmentVersion{{ID: "preview-segment-0", Index: 0, Revision: 7}}, DispatchPolicy: DramaDispatchSelectedOnly}
	view, err := s.PreviewStudioDramaAction(t.Context(), session, "1", project, req)
	if err != nil || !view.Allowed || provider.quotes.Load() != 2 || view.Budget.MaxPoints != "1000" || view.Budget.RemainingPoints != "600" {
		t.Fatalf("fresh quote %v, %v", view.Allowed, err)
	}
	key := dramaQuoteTarget{"1", project, "preview-episode-0", "preview-segment-0", p, e, 7}
	if last, ok := s.lastDramaQuote(key, time.Now()); !ok || last.Model != "video-model" || last.Points != "400" {
		t.Fatalf("agent quote %+v", last)
	}
	state := &cloudAgentRuntime{Request: CloudAgentRequest{PageContext: &AgentPageContext{Kind: "drama", ProjectID: project, EpisodeID: key.episode, SegmentID: key.segment}}}
	call := cloudAgentCall{ID: "read"}
	call.Function.Name = "drama_get_context"
	call.Function.Arguments = "{}"
	value, err := cloudAgentHandleDramaGetContext(s.repo, "1", state, call, s)
	if err != nil {
		t.Fatal(err)
	}
	context := value.(map[string]any)
	body, err := json.Marshal(context)
	if err != nil || context["lastSegmentQuote"] == nil || !strings.Contains(string(body), `"total":"800"`) || strings.Contains(string(body), view.PreviewID) || strings.Contains(string(body), "exb_") || provider.quotes.Load() != 2 {
		t.Fatalf("agent context quote missing, leaked, or repriced: %v", err)
	}
	if _, ok := s.lastDramaQuote(key, time.Now().Add(time.Minute)); ok {
		t.Fatal("expired quote")
	}
	key.segmentRevision++
	if _, ok := s.lastDramaQuote(key, time.Now()); ok {
		t.Fatal("stale segment quote")
	}
	if provider.otherWrites.Load() != 0 {
		t.Fatal("unexpected upstream write")
	}
	for _, v := range []any{&model.DramaCommand{}, &model.DramaJob{}, &model.Task{}} {
		var n int64
		if err = db.Model(v).Count(&n).Error; err != nil || n != 0 {
			t.Fatalf("unexpected write %T count=%d %v", v, n, err)
		}
	}
}
