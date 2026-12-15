package app

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/platformintegration"
)

func studioTestImagePolicy() *platformclient.AgentImagePolicy {
	return &platformclient.AgentImagePolicy{MaxImagesPerInspection: 16, MaxImageObservationsPerRun: 16, MaxSourceImageBytes: 32 << 20, MaxEncodedImagesBytes: 32 << 20, MaxRequestBytes: 32 << 20}
}

func TestStudioAgentImageInspectionExposure(t *testing.T) {
	const name = "canvas_inspect_image"
	for _, tc := range []struct {
		name   string
		canvas bool
		vision bool
		want   bool
	}{
		{"authorized read-only canvas", true, true, true},
		{"no image policy", true, false, false},
		{"no canvas", false, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := CloudAgentRequest{ChannelID: StudioPlatformChannelID, PermissionMode: "read_only", PlatformImagePolicyRequired: true}
			if tc.canvas {
				req.ContextScope = []string{"canvas"}
			}
			if tc.vision {
				req.PlatformImageInputPolicy = studioTestImagePolicy()
			}
			req.VisionEnabled = (&Service{}).cloudAgentVisionEnabled(req)
			declared := false
			for _, tool := range cloudAgentTools(req) {
				if tool["function"].(map[string]any)["name"] == name {
					declared = true
				}
			}
			if allowed := cloudAgentToolAllowed(req, name); declared != tc.want || allowed != tc.want {
				t.Fatalf("inspect image: declared=%t allowed=%t want=%t", declared, allowed, tc.want)
			}
		})
	}
}

func TestStudioAgentImagePolicyStages(t *testing.T) {
	p := studioTestImagePolicy()
	for _, count := range []int{1, 16} {
		if err := studioImageInspectionBudget(p, count, 0); err != nil {
			t.Fatal(err)
		}
	}
	for _, pair := range [][2]int{{17, 0}, {2, 15}, {1, 16}, {0, 0}, {1, -1}} {
		if studioImageInspectionBudget(p, pair[0], pair[1]) == nil {
			t.Fatalf("invalid inspection budget accepted: %v", pair)
		}
	}
	if studioImageSourceLimit(p, 32<<20) != nil || studioImageSourceLimit(p, 32<<20+1) == nil || studioImageSourceLimit(p, 0) == nil {
		t.Fatal("source boundary not enforced")
	}
	if studioImageRequestLimit(p, 32<<20, 32<<20) != nil || studioImageRequestLimit(p, 32<<20+1, 1) == nil || studioImageRequestLimit(p, 1, 32<<20+1) == nil {
		t.Fatal("encoded and final body boundaries are not independent")
	}
	p.MaxEncodedImagesBytes, p.MaxRequestBytes = 40, 90
	if studioImageRequestLimit(p, 40, 90) != nil || studioImageRequestLimit(p, 41, 90) == nil || studioImageRequestLimit(p, 40, 91) == nil {
		t.Fatal("stricter published limits not enforced")
	}
}

func TestStudioAgentImagePolicyAuthorization(t *testing.T) {
	s := &Service{}
	req := CloudAgentRequest{ChannelID: StudioPlatformChannelID, PlatformImageInputPolicy: studioTestImagePolicy()}
	if !s.cloudAgentVisionEnabled(req) {
		t.Fatal("policy-only published model should expose vision")
	}
	if s.cloudAgentChannelTextCapability(req) != nil {
		t.Fatal("image policy invented a text token budget")
	}
	req.PlatformTextCapability = &platformclient.TextCapability{MaxImages: 0, MaxImageBytes: 0}
	if s.cloudAgentVisionEnabled(req) {
		t.Fatal("policy overrode an explicit legacy closure")
	}
	req.PlatformTextCapability = &platformclient.TextCapability{MaxImages: 2, MaxImageBytes: 512}
	refs, err := s.cloudAgentVisionReferences(req)
	if err != nil || refs.MaxImages != 2 || refs.MaxImageBytes != 512 {
		t.Fatalf("legacy restriction lost: %+v %v", refs, err)
	}
	req.PlatformImageInputPolicy.MaxImagesPerInspection = 0
	if s.cloudAgentVisionEnabled(req) {
		t.Fatal("invalid published policy accepted")
	}
	req.PlatformTextCapability, req.PlatformImageInputPolicy = nil, nil
	if s.cloudAgentVisionEnabled(req) {
		t.Fatal("missing policy and declaration accepted")
	}
	// Already-frozen legacy runs keep the declared contract.
	req.PlatformTextCapability = &platformclient.TextCapability{MaxImages: 1, MaxImageBytes: 512}
	if !s.cloudAgentVisionEnabled(req) {
		t.Fatal("legacy recovery unexpectedly disabled")
	}
	req.PlatformImagePolicyRequired = true
	if s.cloudAgentVisionEnabled(req) {
		t.Fatal("new run used legacy positive limits without the required policy")
	}
}

func studioPolicyBodyRequest(images int) CreateTaskRequest {
	parts := []any{map[string]any{"type": "text", "text": "describe"}}
	for range images {
		parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]any{"url": "resource:fixture"}})
	}
	return CreateTaskRequest{Type: "canvas_text", Prompt: "describe", Input: map[string]any{
		"textOptions":   map[string]any{"maxOutputTokens": 4096},
		"config":        map[string]any{"channelId": StudioPlatformChannelID},
		"agentRequests": map[string]any{"canonical": canonicalAgentRequest{Messages: []map[string]any{{"role": "user", "content": parts}}, ToolChoice: "auto"}},
	}}
}

func TestStudioAgentImagePolicyFinalNativeBody(t *testing.T) {
	pixels := "data:image/png;base64,aGVsbG8="
	for _, protocol := range []platformclient.TextProtocol{platformclient.ChatCompletions, platformclient.Responses, platformclient.Messages} {
		t.Run(string(protocol), func(t *testing.T) {
			selected := platformintegration.ModelSelection{Name: "fixture", Kind: "text", TextProtocol: protocol, ImageInputPolicy: studioTestImagePolicy()}
			images := map[string]string{"resource:fixture": pixels}
			body, err := studioTextBodyWithImages(studioPolicyBodyRequest(17), selected, images)
			if err != nil || strings.Count(string(body), "aGVsbG8=") != 17 {
				t.Fatalf("inspection limit leaked into historical wire image count: %v", err)
			}
			selected.ImageInputPolicy.MaxRequestBytes = int64(17*len("aGVsbG8=") - 1)
			if _, err := studioTextBodyWithImages(studioPolicyBodyRequest(17), selected, images); err == nil || !strings.Contains(err.Error(), "图片内容超过") {
				t.Fatal("repeated payloads should fail before JSON expansion")
			}
			selected.ImageInputPolicy.MaxRequestBytes = int64(len(body))
			if _, err := studioTextBodyWithImages(studioPolicyBodyRequest(17), selected, images); err != nil {
				t.Fatalf("exact final boundary rejected: %v", err)
			}
			selected.ImageInputPolicy.MaxRequestBytes--
			if _, err := studioTextBodyWithImages(studioPolicyBodyRequest(17), selected, images); err == nil {
				t.Fatal("repeated historical images escaped final JSON limit")
			}
			selected.ImageInputPolicy = studioTestImagePolicy()
			selected.ImageInputPolicy.MaxEncodedImagesBytes = int64(len(pixels) - 1)
			if _, err := studioTextBodyWithImages(studioPolicyBodyRequest(1), selected, images); err == nil {
				t.Fatal("prepared data URL limit ignored")
			}
			selected.ImageInputPolicy = studioTestImagePolicy()
			selected.TextCapability = &platformclient.TextCapability{MaxImages: 1, MaxImageBytes: 1024, MaxOutputTokens: 4096}
			if _, err := studioTextBodyWithImages(studioPolicyBodyRequest(2), selected, images); err == nil {
				t.Fatal("legacy model image count relaxed")
			}
			selected.ImageInputPolicy = nil
			selected.ImagePolicyRequired = true
			if _, err := studioTextBodyWithImages(studioPolicyBodyRequest(1), selected, images); err == nil {
				t.Fatal("new image request used legacy limits without a policy")
			}
			selected.TextCapability, selected.ImageInputPolicy = nil, nil
			if _, err := studioTextBodyWithImages(studioPolicyBodyRequest(1), selected, images); err == nil {
				t.Fatal("image body accepted without a contract")
			}
			plain := CreateTaskRequest{Prompt: "text only", Input: map[string]any{"config": map[string]any{"channelId": StudioPlatformChannelID}}}
			plain.Input["textOptions"] = map[string]any{"maxOutputTokens": 4096}
			if _, err := studioTextBody(plain, selected); err != nil {
				t.Fatalf("missing image policy blocked plain text: %v", err)
			}
		})
	}
}

func TestStudioAgentImagePolicyHistoryKeepsMoreThanInspectionLimit(t *testing.T) {
	s, _, _ := cloudAgentVisionFixture(t)
	req := CloudAgentRequest{ChannelID: StudioPlatformChannelID, PlatformImageInputPolicy: studioTestImagePolicy()}
	canonical := canonicalAgentRequest{}
	for range 17 {
		canonical.Messages = append(canonical.Messages, map[string]any{"role": "user", "content": []any{map[string]any{"type": "image_url", "image_url": map[string]any{"url": "resource:ref-one"}}}})
	}
	before, _ := json.Marshal(canonical)
	refs, err := s.cloudAgentImageReferences("user", req, &canonical)
	after, _ := json.Marshal(canonical)
	if err != nil || len(refs) != 1 || string(before) != string(after) {
		t.Fatalf("policy-only history silently truncated: %v refs=%d", err, len(refs))
	}
	if _, err := s.cloudAgentImageReferences("other", req, &canonical); err == nil {
		t.Fatal("foreign historical resource accepted")
	}
	state := cloudAgentRuntime{Request: req}
	state.Request.PlatformImageInputPolicy.MaxImageObservationsPerRun = 1
	call := cloudAgentStoryboardCall(t, "canvas_inspect_image", "inspect", map[string]any{"nodeIds": []string{"cat", "hero"}, "purpose": "compare"})
	if _, err := s.prepareCloudAgentImageInspection("user", "agent-canvas", &state, call); err == nil {
		t.Fatal("published observation budget ignored")
	}
	state.Request.PlatformImageInputPolicy = studioTestImagePolicy()
	state.Request.PlatformImageInputPolicy.MaxSourceImageBytes = 1
	call = cloudAgentStoryboardCall(t, "canvas_inspect_image", "inspect", map[string]any{"nodeId": "cat"})
	if _, err := s.prepareCloudAgentImageInspection("user", "agent-canvas", &state, call); err == nil {
		t.Fatal("original resource exceeded policy before read")
	}
}

func TestStudioAgentImagePolicySeparatesInspectionAndPendingBatch(t *testing.T) {
	s, _, _ := cloudAgentVisionFixture(t)
	for _, legacyLimit := range []int{0, 1, 2} {
		t.Run(fmt.Sprintf("legacy-limit=%d", legacyLimit), func(t *testing.T) {
			policy := studioTestImagePolicy()
			policy.MaxImagesPerInspection, policy.MaxImageObservationsPerRun = 1, 2
			state := cloudAgentRuntime{Request: CloudAgentRequest{ChannelID: StudioPlatformChannelID, PlatformImageInputPolicy: policy}}
			if legacyLimit > 0 {
				state.Request.PlatformTextCapability = &platformclient.TextCapability{MaxImages: legacyLimit, MaxImageBytes: 1 << 20}
			}
			for i, node := range []string{"cat", "hero", "cat"} {
				call := cloudAgentStoryboardCall(t, "canvas_inspect_image", "batch-inspect", map[string]any{"nodeId": node})
				result, err := s.prepareCloudAgentImageInspection("user", "agent-canvas", &state, call)
				if i == 2 || legacyLimit == 1 && i == 1 {
					if err == nil {
						t.Fatal("run budget or explicit legacy pending limit bypassed")
					}
					break
				}
				if err != nil {
					t.Fatalf("per-inspection policy incorrectly constrained pending batch at %d: %v", i, err)
				}
				inspection := result.(cloudAgentImageInspection)
				state.markCanvasImageInspection(node, true)
				cloudAgentStageImageInspection(&state, inspection)
			}
			if legacyLimit != 1 && (len(state.PendingImageInspections) != 2 || state.cloudAgentImageInspectionCalls() != 2) {
				t.Fatal("two single-image tool calls did not share the batch")
			}
		})
	}
}
