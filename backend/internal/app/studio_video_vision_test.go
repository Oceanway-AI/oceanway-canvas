package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestStudioCompressedVisionRestoresViewCoordinates(t *testing.T) {
	state := cloudAgentRuntime{Request: CloudAgentRequest{VisionEnabled: true, ChannelID: StudioPlatformChannelID, PlatformImageInputPolicy: studioTestImagePolicy()}}
	view := state.inspectionReceipt(map[string]any{"nodeId": "source", "requestedMs": int64(0), "sourceVersion": "pinned", "purpose": "private-caption"}, "resource:private-asset#frame", "check", 1)
	state.rememberImageView(view)
	state.ImageInspectionReads = map[string]int{view.CacheKey: 1}
	state.rememberImageView(view)
	state.ImageInspectCalls = 2
	state.ContextCompactionCount = 1
	saved, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	var restored cloudAgentRuntime
	if err := json.Unmarshal(saved, &restored); err != nil {
		t.Fatal(err)
	}
	canonical := canonicalAgentRequest{}
	cloudAgentAttachRunContext(&canonical, &restored)
	if len(canonical.Messages) != 1 {
		t.Fatalf("missing prior views: %v", canonical.Messages)
	}
	text := stringField(canonical.Messages[0], "content")
	if strings.Count(text, `"nodeId":"source"`) != 1 || !strings.Contains(text, `"requestedMs":0`) || !strings.Contains(text, `"remainingImages":14`) || !strings.Contains(text, `"sourceVersion":"pinned"`) || strings.Contains(text, "private-") {
		t.Fatalf("view recovery lost version, budget or privacy: %s", text)
	}
}

func TestStudioInspectionRestoresOnlyPinnedVersion(t *testing.T) {
	s, db, _ := cloudAgentVisionFixture(t)
	state := cloudAgentRuntime{Request: CloudAgentRequest{ChannelID: StudioPlatformChannelID, PlatformImageInputPolicy: studioTestImagePolicy()}}
	inspect := func() cloudAgentImageInspection {
		result, err := s.prepareCloudAgentImageInspection("user", "agent-canvas", &state, cloudAgentStoryboardCall(t, "canvas_inspect_image", "inspect", map[string]any{"nodeIds": []string{"cat"}, "purpose": "核对"}))
		if err != nil {
			t.Fatal(err)
		}
		return result.(cloudAgentImageInspection)
	}
	first := inspect()
	state.ImageInspectionReads = map[string]int{first.CacheKey: 1}
	state.markCanvasImageAttached("cat")
	state.Canonical.Messages = []map[string]any{cloudAgentPairingAssistantMessage("first"), {"role": "user", "content": cloudAgentImageContentParts(first)}}
	for i := range cloudAgentImageRetentionRounds {
		state.Canonical.Messages = append(state.Canonical.Messages, cloudAgentPairingAssistantMessage(fmt.Sprint(i)))
	}
	if _, n := cloudAgentPruneInspectedImages(&state.Canonical, nil); n != 1 {
		t.Fatal("original image not pruned")
	}
	raw, _ := json.Marshal(state)
	state = cloudAgentRuntime{}
	if err := json.Unmarshal(raw, &state); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.CanvasProject{}).Where("id = ?", "agent-canvas").Update("revision", 4).Error; err != nil {
		t.Fatal(err)
	}
	next := inspect()
	if next.Receipt["repeat"] != true || next.Receipt["remainingImages"] != 14 || next.Receipt["viewVersion"] != first.Receipt["viewVersion"] {
		t.Fatal(next.Receipt)
	}
	cloudAgentStageImageInspection(&state, next)
	cloudAgentFlushPendingImages(&state)
	refs, err := s.cloudAgentImageReferences("user", state.Request, &state.Canonical)
	if err != nil || len(refs) != 1 || refs[0].StorageKey != "resource:ref-one" {
		t.Fatalf("restored pixels not referenced: %v %v", refs, err)
	}
	canvas, err := s.repo.CanvasProjectForUser("user", "agent-canvas")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(canvas).Update("payload_json", strings.ReplaceAll(canvas.PayloadJSON, "resource:ref-one", "resource:ref-two")).Error; err != nil {
		t.Fatal(err)
	}
	changed := inspect()
	if changed.Receipt["repeat"] != nil || changed.Receipt["viewVersion"] == first.Receipt["viewVersion"] {
		t.Fatal("replaced asset treated as original")
	}
}

func TestStudioVideoObservationTimeAndRebuild(t *testing.T) {
	ff, err := renderFfmpegBinary()
	if err != nil {
		t.Skip(err)
	}
	path := filepath.Join(t.TempDir(), "input.mp4")
	if b, err := exec.Command(ff, "-loglevel", "error", "-f", "lavfi", "-i", "color=red:s=640x360:r=24:d=1[a];color=blue:s=640x360:r=24:d=1[b];[a][b]concat=n=2:v=1:a=0", "-c:v", "mpeg4", path).CombinedOutput(); err != nil {
		t.Fatalf("%s %v", b, err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	index, err := renderVideoObservations(t.Context(), raw, videoSpan{0, 2000})
	if err != nil || len(index) != 1 || len(index[0].times) < 4 || index[0].times[0] != 0 || index[0].times[len(index[0].times)-1] != 1958 || len(index[0].cuts) == 0 || index[0].cuts[0] != 1000 {
		t.Fatalf("index timestamps/cuts incorrect: %d views %v", len(index), err)
	}
	points := []videoSpan{{From: 1999}, {From: 999}, {From: 1000}, {From: 0}, {From: 1958}}
	batch, err := renderVideoKeyframes(t.Context(), raw, points)
	if err != nil || len(batch) != len(points) {
		t.Fatal("missing batch", err)
	}
	for _, point := range points {
		ms := point.From
		span := videoSpan{From: ms}
		frames, err := renderVideoObservations(t.Context(), raw, span)
		if err != nil || len(frames) != 1 {
			t.Fatalf("at %d: %v", ms, err)
		}
		im, err := jpeg.Decode(bytes.NewReader(frames[0].jpeg))
		if err != nil || im.Bounds().Dx() != 640 || im.Bounds().Dy() != 360 {
			t.Fatalf("frame scaled: %v", err)
		}
		r, _, b, _ := im.At(320, 180).RGBA()
		if (r > b) != (ms < 1000) || frames[0].times[0] > ms || ms-frames[0].times[0] > 42 || ms == 1958 && frames[0].times[0] != 1958 {
			t.Fatalf("wrong frame at %d: %v", ms, frames[0].times)
		}
		key := frames[0].view(span, 0)
		if got := batch[point]; got.view(span, 0) != key || got.times[0] != frames[0].times[0] {
			t.Fatalf("batch disagrees with individual observation at %d: %v vs %v", ms, got.times, frames[0].times)
		}
		s, _, err := parseVideoView(key, 2000)
		rebuilt, e := renderVideoObservations(t.Context(), raw, s)
		if err != nil || e != nil || key != rebuilt[0].view(s, 0) {
			t.Fatal("recovery changed the view")
		}
	}
}

func TestRecreationLongSourceInspection(t *testing.T) {
	path := os.Getenv("RECREATION_TEST_LONG_SOURCE")
	if path == "" {
		t.Skip("local 60s reference not supplied")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var spans []videoSpan
	for _, ms := range []int64{1000, 12000, 18500, 21000, 26000, 29000, 36000, 41000, 45000, 48000, 53500} {
		spans = append(spans, videoSpan{From: ms})
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	start := time.Now()
	batch, err := renderVideoKeyframes(ctx, raw, spans)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range spans {
		v := batch[s]
		if len(v.times) != 1 || v.times[0] != s.From || v.width != 720 || v.height != 1280 {
			t.Fatalf("incorrect source view at %d: %v %dx%d", s.From, v.times, v.width, v.height)
		}
	}
	t.Logf("inspected %d full resolution frames in %s", len(batch), time.Since(start))
}
