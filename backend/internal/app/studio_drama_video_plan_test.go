package app

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/platformintegration"
	"yingce/backend/internal/protocol"
)

func TestStudioDramaVideoPlanChangedModelReadOnly(t *testing.T) {
	next := studioNativeFixtureModel(t, "modelark.video")
	next.ModelName = "video-next"
	var profile map[string]any
	if err := json.Unmarshal([]byte(strings.ReplaceAll(string(next.MediaGenerationProfile), "image-model", next.ModelName)), &profile); err != nil {
		t.Fatal(err)
	}
	profile["variants"].([]any)[0].(map[string]any)["media_generation_v1"] = true
	next.MediaGenerationProfile, _ = json.Marshal(profile)
	s, db, session, provider, _ := newDramaPreviewFixture(t, next)
	const project = "preview-project"
	before, err := s.repo.StudioExecution("1", project)
	if err != nil {
		t.Fatal(err)
	}
	p, e := int64(3), int64(5)
	choice := DramaModelChoice{ChannelID: StudioPlatformChannelID, ModelKey: next.ModelName}
	input := DramaActionPreviewRequest{Operation: "segment.generate", Target: DramaActionTarget{EpisodeID: "preview-episode-0", Segments: []int{0}},
		Input: DramaActionPreviewInput{OnlySelected: true, VideoModel: &choice}, ExpectedProductionRevision: &p, ExpectedEpisodeRevision: &e,
		ExpectedSegments: []DramaActionSegmentVersion{{ID: "preview-segment-0", Index: 0, Revision: 7}}, DispatchPolicy: DramaDispatchSelectedOnly}
	preview, err := s.PreviewStudioDramaAction(t.Context(), session, "1", project, input)
	if err != nil || !preview.Allowed || provider.quotes.Load() != 1 || provider.otherWrites.Load() != 0 {
		t.Fatalf("new model preview: %v %v", preview.Dependencies, err)
	}
	if plan, ok := preview.Effects["referencePlan"].(map[string]any); !ok || plan["operation"] == "" || plan["referenceCapacity"] == nil {
		t.Fatalf("missing transient model plan: %+v", preview.Effects)
	}
	after, err := s.repo.StudioExecution("1", project)
	if err != nil || before.EnvelopeEncrypted != after.EnvelopeEncrypted || before.AuthorizationEncrypted != after.AuthorizationEncrypted {
		t.Fatal("preview changed production grant")
	}
	var segment model.DramaSegment
	if err = db.First(&segment, "id = ?", "preview-segment-0").Error; err != nil || segment.VideoModelJSON != "" || segment.Revision != 7 {
		t.Fatal("preview changed saved segment")
	}
	for _, entity := range []any{&model.DramaCommand{}, &model.DramaJob{}, &model.Task{}} {
		var count int64
		if err = db.Model(entity).Where("project_id = ?", project).Count(&count).Error; err != nil || count != 0 {
			t.Fatalf("unexpected preview writes: %T %d %v", entity, count, err)
		}
	}
}

func TestStudioDramaVideoPlanNativeModeSwitch(t *testing.T) {
	selected, err := platformintegration.SelectModel(studioNativeFixtureModel(t, "modelark.video"), "choice")
	if err != nil {
		t.Fatal(err)
	}
	selected.GenerationV1 = true
	maxImages := int64(4)
	selected.NativeRequest.References = []platformintegration.NativeReferenceSlot{{Role: "reference_image", MaxItems: &maxImages}}
	frame := selected
	hard := *selected.NativeRequest
	hard.References = []platformintegration.NativeReferenceSlot{{Role: "first_frame"}, {Role: "last_frame"}}
	frame.NativeRequest = &hard
	frame.ID = "frames"
	frozen := dramaVideoFixture()
	frozen.Ratios = []string{"adaptive"}
	media := studioDramaMediaModel{Caps: ModelCapabilityConfig{Video: &frozen}, Variants: []platformintegration.ModelSelection{frame, selected}}
	if i, _ := studioDramaVideoSupply(media.Variants); i != 1 {
		t.Fatal("frame variant used for multi-reference estimate")
	}
	profile, err := studioDramaVideoProfile(media, "video")
	if err != nil || !profile.supportsTailFrame() || profile.tailFrameOperation(true) != "reference_to_video" || profile.tailFrameMode() != protocol.DramaTailFrameReference || profile.video.maxImagesFor("reference_to_video") != 4 {
		t.Fatalf("wrong profile: %+v, %v", profile, err)
	}
	if profile.screen("9:16", profile.effectiveResolution("480p")).Issue != "" || profile.effectiveResolution("480p") != "" || profile.effectiveResolution("720p") == "" || frozen.Ratios[0] != "adaptive" {
		t.Fatal("incompatible defaults leaked across modes")
	}
	// Role declarations from two mutually exclusive supplies do not form an omni slot.
	selected.NativeRequest.References = append(selected.NativeRequest.References, hard.References...)
	selected.NativeRequest.SupplyAlternatives, _ = json.Marshal([]platformintegration.NativeSupplyAlternative{
		{References: hard.References}, {References: selected.NativeRequest.References[:1]},
	})
	profile, err = studioDramaVideoProfile(media, "video")
	if err != nil || profile.tailFrameMode() != protocol.DramaTailFrameReference || profile.tailFrameOperation(true) != "reference_to_video" {
		t.Fatalf("incompatible supplies merged: %v, %v", profile, err)
	}
}

func TestStudioDramaVideoPlanSceneDependencies(t *testing.T) {
	shots := []model.DramaShot{{SegmentIndex: 0, Scene: "咖啡馆"}, {SegmentIndex: 1, Scene: "咖啡馆"}, {SegmentIndex: 2, Scene: "汽修店"}}
	for mode, expected := range map[string][]bool{
		DramaContinuityScene:     {false, true, false},
		DramaContinuityTailFrame: {false, true, true},
		DramaContinuityParallel:  {false, false, false},
	} {
		for i, want := range expected {
			if got := dramaSegmentNeedsTail(DramaSettings{VideoContinuity: mode}, shots, i); got != want {
				t.Fatalf("%s segment %d needs tail: %v", mode, i, got)
			}
		}
	}
}

func TestStudioDramaVideoPlanContinuityAndPromptOrder(t *testing.T) {
	video := dramaVideoFixture()
	video.Operations = []string{"reference_to_video", "text_to_video"}
	video.referenceContract = &protocol.VideoReferenceContract{DramaTailFrame: protocol.DramaTailFrameReference}
	casts := map[string]model.DramaCast{"hero": {ID: "hero", Kind: "character", Name: "主角", ImageResourceID: "look", ImageStatus: model.DramaMediaReady}}
	prepare := dramaSegmentPreparation{
		videoProfile: func(DramaModelChoice) (dramaVideoProfile, error) {
			return dramaProfileFromCapability(&ModelCapabilityConfig{Video: &video}, "test")
		},
		resource: func(id string) (*model.Resource, error) {
			return &model.Resource{ID: id, Kind: "image", Status: model.ResourceStatusReady, MimeType: "image/png"}, nil
		},
		speakerIndex: dramaSpeakerIndex(casts),
	}
	previous := &model.DramaSegment{VideoStatus: model.DramaMediaReady, TailFrameResourceID: "tail"}
	for _, tc := range []struct {
		name, mode        string
		cut               bool
		prior             *model.DramaSegment
		wantTail, pending bool
	}{
		{"first", DramaContinuityScene, false, nil, false, false},
		{"same", DramaContinuityScene, false, previous, true, false},
		{"cut", DramaContinuityScene, true, previous, false, false},
		{"parallel", DramaContinuityParallel, false, previous, false, false},
		{"all", DramaContinuityTailFrame, true, previous, true, false},
		{"pending", DramaContinuityScene, false, &model.DramaSegment{}, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settings := DramaSettings{VideoContinuity: tc.mode}.normalized()
			settings.AspectRatio = "9:16"
			draft := dramaSegmentDraft{view: DramaSegmentView{DurationMs: 5000, Request: DramaSegmentRequest{References: []DramaSegmentReference{{Label: "参考图1", Name: "主角", Kind: "character", CastID: "hero"}}}}}
			draft.input.NewScene = tc.cut
			segment := model.DramaSegment{VideoPromptOverride: "参考图1走向门口"}
			req, images, _, err := prepare.prepare(settings, draft, segment, tc.prior, casts)
			if err != nil || req.Operation != "reference_to_video" || req.FirstFramePending != tc.pending || req.TailFrameAsReference != tc.wantTail || !req.References[0].Sent {
				t.Fatalf("request %+v, %v", req, err)
			}
			plan := cloudAgentDramaVideoInput(DramaSegmentView{Request: req})
			want := []string{"参考图1：主角"}
			if tc.wantTail && !tc.pending {
				want = []string{"参考图1：开场参考（上一段尾帧）", "参考图2：主角"}
				if images[0].(map[string]any)["role"] != "reference_image" {
					t.Fatal("opening attached as hard frame")
				}
			}
			if !reflect.DeepEqual(plan["referenceImages"], want) || len(images) != len(want) || plan["previousTailPending"] != tc.pending {
				t.Fatalf("wrong agent input %+v, images %v", plan, images)
			}
			if tc.pending {
				if req.FirstFrameResourceID != "" || req.ReferenceCapacity != 5 {
					t.Fatal("pending tail must reserve capacity only")
				}
				return
			}
			metadata := map[string]any{}
			prompt := req.submissionPrompt(segment, metadata)
			if _, found := metadata["videoStartFrameNodeId"]; found {
				t.Fatal("mixed frame binding")
			}
			data, _ := json.Marshal(map[string]any{"referenceImages": images, "metadata": metadata})
			var input canvasGenerationInput
			if err := json.Unmarshal(data, &input); err != nil {
				t.Fatal(err)
			}
			resolved, err := studioNativeDramaPrompt(prompt, input)
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantTail {
				if !strings.Contains(resolved, "参考图1作为本段的开场参考") || !strings.Contains(resolved, "参考图2走向门口") || strings.Contains(resolved, "参考图0") {
					t.Fatalf("wrong numbering: %s", resolved)
				}
				history := dramaTakeImages(string(data))
				if history == nil || (*history)[0].Label != "开场参考" {
					t.Fatal("wrong history label")
				}
			} else if !strings.Contains(resolved, "参考图1走向门口") {
				t.Fatalf("unexpected renumbering %s", resolved)
			}
		})
	}
}

func TestStudioDramaVideoPlanHardFrameIsSeparate(t *testing.T) {
	video := dramaVideoFixture()
	prepare := dramaSegmentPreparation{
		videoProfile: func(DramaModelChoice) (dramaVideoProfile, error) {
			return dramaProfileFromCapability(&ModelCapabilityConfig{Video: &video}, "test")
		},
		resource: func(id string) (*model.Resource, error) {
			return &model.Resource{ID: id, Kind: "image", Status: model.ResourceStatusReady, MimeType: "image/png"}, nil
		},
	}
	settings := DramaSettings{VideoContinuity: DramaContinuityScene}.normalized()
	settings.AspectRatio = "9:16"
	previous := &model.DramaSegment{VideoStatus: model.DramaMediaReady, TailFrameResourceID: "tail"}
	casts := map[string]model.DramaCast{"hero": {ID: "hero", Kind: "character", Name: "主角", ImageResourceID: "look", ImageStatus: model.DramaMediaReady}}
	prepare.speakerIndex = dramaSpeakerIndex(casts)
	prepareDraft := func(prompt string) (DramaSegmentRequest, []any, error) {
		draft := dramaSegmentDraft{view: DramaSegmentView{DurationMs: 5000, Request: DramaSegmentRequest{References: []DramaSegmentReference{{Label: "参考图1", Name: "主角", Kind: "character", CastID: "hero"}}}}}
		req, images, _, err := prepare.prepare(settings, draft, model.DramaSegment{VideoPromptOverride: prompt}, previous, casts)
		return req, images, err
	}
	req, images, err := prepareDraft("主角走向门口")
	if err != nil || req.Operation != "image_to_video" || req.TailFrameAsReference || len(images) != 1 || images[0].(map[string]any)["role"] != "first_frame" || req.References[0].Sent {
		t.Fatalf("hard frame should exclude gallery: %+v %v %v", req, images, err)
	}
	if _, _, err = prepareDraft("参考图1走向门口"); err == nil {
		t.Fatal("cannot accept a numbered role that is not sent")
	}
}

func TestStudioDramaVideoPlanAudioAndRequestPrice(t *testing.T) {
	spec := platformintegration.ModelSelection{Kind: "video", NativeEndpoint: platformintegration.NativeEndpoint{Bindings: map[string]string{"/resolution": "/resolution"}}}
	cfg := map[string]any{"vquality": "720p", "videoGenerateAudio": "false"}
	if args, ok := dramaNativeParameters(spec, cfg); !ok || len(args) != 1 || args["/resolution"] != "720p" {
		t.Fatalf("unsupported off must be omitted %v %t", args, ok)
	}
	cfg["videoGenerateAudio"] = "true"
	if _, ok := dramaNativeParameters(spec, cfg); ok {
		t.Fatal("requested sound was silently dropped")
	}
	spec.Bindings["/generate_audio"] = "/generate_audio"
	if args, ok := dramaNativeParameters(spec, cfg); !ok || args["/generate_audio"] != true {
		t.Fatal("explicit sound lost")
	}
	raw := json.RawMessage(`{"version":"v","status":"usage_dependent","display_items":[{"basis":"unit","dimension":"requests","rate_unit":"count","amount":"800","specification":{"resolution":"720p"}}]}`)
	facts := studioDramaMediaEstimateFacts("video", []byte(`{"resolution":"720p","duration":10}`))
	if amount, ok := studioDramaMediaDisplayPrice(raw, facts); !ok || amount.RatString() != "800" {
		t.Fatalf("per request projection %v %t", amount, ok)
	}
	facts["resolution"] = "1080p"
	if _, ok := studioDramaMediaDisplayPrice(raw, facts); ok {
		t.Fatal("invented price for missing tier")
	}
}
