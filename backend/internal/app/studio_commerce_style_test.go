package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/ecommerceagent"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platformintegration"
)

func TestStudioCustomStyleResumesOriginalTask(t *testing.T) {
	s, db := mockEcommerceAgentService(t)
	if err := db.AutoMigrate(&model.EcommerceCreativeRecommendation{}, &model.StudioExecution{}, &model.Task{}, &model.EcommerceRound{}); err != nil {
		t.Fatal(err)
	}
	project, err := s.CreateEcommerceProject("owner")
	if err != nil {
		t.Fatal(err)
	}
	directions, err := s.RecommendEcommerceCreativeDirectionsContext(context.Background(), "owner", EcommerceCreativeDirectionsRequest{ProjectID: project.ID, ProductName: "耳机", Platform: "taobao", Count: 1})
	if err != nil {
		t.Fatal(err)
	}
	s.studioPlatform = &platformintegration.Gateway{}
	choice := EcommerceStyleChoice{DirectionID: "custom", Name: "手工风格", Description: "清楚展示产品材质"}
	intent, _ := json.Marshal([]any{directions.RecommendationID, choice})
	command := fmt.Sprintf("commerce-style-%x", sha256.Sum256(intent))
	task := model.Task{ID: studioTaskID("owner", command), UserID: "owner", ProjectID: project.ID, Type: "canvas_text", Status: model.TaskStatusRunning}
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.StudioExecution{TaskID: task.ID, UserID: "owner", CommandID: command, IntentHash: "fixture", State: "submitted", EnvelopeEncrypted: "fixture"}).Error; err != nil {
		t.Fatal(err)
	}
	for range 2 {
		value, err := s.SelectStudioEcommerceStyle(context.Background(), platformclient.SessionContext{}, "owner", directions.RecommendationID, choice)
		if err != nil {
			t.Fatal(err)
		}
		if value.(map[string]any)["taskId"] != task.ID {
			t.Fatal("pending style lost original task")
		}
	}
	preset, _ := ecommerceagent.StylePresetByKey(ecommerceagent.DefaultStylePresetKey)
	result := preset.Recommendation()
	encoded, _ := json.Marshal(result)
	output, _ := json.Marshal(map[string]string{"text": string(encoded)})
	if err := db.Model(&task).Updates(map[string]any{"status": model.TaskStatusSucceeded, "result_json": string(output)}).Error; err != nil {
		t.Fatal(err)
	}
	for range 2 {
		value, err := s.SelectStudioEcommerceStyle(context.Background(), platformclient.SessionContext{}, "owner", directions.RecommendationID, choice)
		if err != nil {
			t.Fatal(err)
		}
		if value.(*EcommerceCreativeDirectionSelection).DirectionID != directions.RecommendationID+"-custom" {
			t.Fatal("custom selection not stored")
		}
	}
	var count int64
	if err := db.Model(&model.Task{}).Where("project_id = ?", project.ID).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("unexpected tasks %d %v", count, err)
	}
	if _, err := s.SelectStudioEcommerceStyle(context.Background(), platformclient.SessionContext{}, "other", directions.RecommendationID, choice); err == nil {
		t.Fatal("foreign style selection allowed")
	}
}
