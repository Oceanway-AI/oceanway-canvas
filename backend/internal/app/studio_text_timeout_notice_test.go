package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/model"
)

func TestStudioTextTimeoutStaysUnknownWithClearNotice(t *testing.T) {
	s, db, _, _ := creationTestService(t)
	lease := time.Now().Add(time.Minute)
	task := model.Task{ID: "timeout-original", UserID: "user", Provider: "platform", Status: model.TaskStatusRunning, LeaseOwner: "worker", LeaseExpiresAt: &lease}
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	err := s.deferStudioTextRecovery(&task, platformclient.TextRecovery{Status: "pending", ResponseTimedOut: true, Failure: &platformclient.TextFailure{Code: "text_request_failed", HTTPStatus: 524}})
	if err != nil {
		t.Fatal(err)
	}
	var got model.Task
	if err := db.First(&got, "id = ?", task.ID).Error; err != nil {
		t.Fatal(err)
	}
	var diagnostic model.TaskExecutionDiagnostic
	if err := json.Unmarshal([]byte(got.ExecutionDiagnosticJSON), &diagnostic); err != nil {
		t.Fatal(err)
	}
	if got.Status != model.TaskStatusRunning || got.NextPollAt == nil || got.Error != "" || diagnostic.SubmissionOutcome != "unknown" || diagnostic.RetryClass != "recover_original" || diagnostic.SubmissionHTTPStatus != 524 {
		t.Fatal("timeout must preserve original recovery and must not claim failure or released funds")
	}
	if !strings.Contains(got.Stage, "结果待确认") || strings.Contains(got.Stage, "费用") || strings.Contains(got.Stage, "HTTP") {
		t.Fatalf("timeout notice=%s", got.Stage)
	}
}
