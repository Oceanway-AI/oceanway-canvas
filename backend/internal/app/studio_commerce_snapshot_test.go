package app

import (
	"encoding/json"
	"strings"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/platformintegration"
)

func TestStudioCommerceNativeStagesKeepRecoverableServerSnapshot(t *testing.T) {
	s, db := mockEcommerceAgentService(t)
	if err := db.AutoMigrate(&model.Task{}, &model.EcommerceRound{}, &model.EcommerceCreativeRecommendation{}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AI_MODE", "disabled")
	s.studioPlatform = &platformintegration.Gateway{}
	project, err := s.CreateEcommerceProject("owner")
	if err != nil {
		t.Fatal(err)
	}
	draft := EcommerceDraft{ProductName: "server-owned-product", ImageType: "set", Platform: "taobao", Language: "zh-CN", Count: 1, ImageModel: "image", Ratio: "1280x720", Resolution: "auto"}
	raw, _ := json.Marshal(draft)
	if err := db.Model(project).Update("draft_json", string(raw)).Error; err != nil {
		t.Fatal(err)
	}
	for _, stage := range []string{"creative-directions", "planning"} {
		t.Run(stage, func(t *testing.T) {
			input := map[string]any{"mode": "text", "metadata": map[string]any{"source": "ecommerce-agent", "stage": stage, "ecommerceProjectId": project.ID, "ecommerceFollowupRequested": false}}
			prompt, err := s.prepareEcommerceWorkbenchTask("owner", input, "original-workbench-contract")
			if err != nil {
				t.Fatal(err)
			}
			if stage == "planning" && !strings.Contains(prompt, "工作台策划") {
				t.Fatal("Platform planning fell back to the disabled legacy provider path")
			}
			input["config"] = map[string]any{"channelId": StudioPlatformChannelID, "model": "writer", "systemPrompt": "must-not-be-published"}
			public, err := studioPublicTaskInput("text", CreateTaskRequest{Input: input})
			if err != nil {
				t.Fatal(err)
			}
			var restored canvasGenerationInput
			if err := json.Unmarshal([]byte(public), &restored); err != nil {
				t.Fatal(err)
			}
			if stringValue(restored.Metadata["stage"]) != stage || stringValue(restored.Metadata["ecommerceProjectId"]) != project.ID {
				t.Fatalf("missing recovery identity: %s", public)
			}
			encoded, _ := json.Marshal(restored.Metadata["ecommerceDraft"])
			var snapshot EcommerceDraft
			if err := json.Unmarshal(encoded, &snapshot); err != nil || snapshot.ProductName != draft.ProductName || snapshot.Count != 1 {
				t.Fatalf("missing owned snapshot: %s %v", encoded, err)
			}
			if strings.Contains(public, "must-not-be-published") || strings.Contains(public, "original-workbench-contract") {
				t.Fatal("private execution input leaked")
			}
		})
	}
}

func TestStudioCommerceUnpreparedMetadataDoesNotPublishDraft(t *testing.T) {
	metadata := studioTaskMetadata(map[string]any{"metadata": map[string]any{"source": "ecommerce-agent", "ecommerceDraft": "unprepared"}})
	if _, ok := metadata["ecommerceDraft"]; ok {
		t.Fatal("unprepared draft published")
	}
}
