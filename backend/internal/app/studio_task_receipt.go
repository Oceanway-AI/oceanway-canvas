package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/model"
)

// Terminal receipt reads never enter a worker, submit a request, settle funds,
// or update a task's execution state. Both Drama views consume this projection.
func (s *Service) refreshDramaTaskReceipts(tasks []model.Task) {
	if !s.UsesPlatformIdentity() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	limit := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i := range tasks {
		select {
		case limit <- struct{}{}:
		case <-ctx.Done():
			wg.Wait()
			return
		}
		wg.Add(1)
		go func(task *model.Task) {
			defer wg.Done()
			defer func() { <-limit }()
			// Retain the original cached receipt when the provider cannot be read.
			_ = s.refreshStudioTaskReceipt(ctx, task)
		}(&tasks[i])
	}
	wg.Wait()
}

func (s *Service) refreshStudioTaskReceipt(ctx context.Context, task *model.Task) error {
	if task.Provider != "platform" || task.Status != model.TaskStatusSucceeded && task.Status != model.TaskStatusFailed {
		return nil
	}
	result := map[string]any{}
	if task.ResultJSON != "" {
		decoder := json.NewDecoder(strings.NewReader(task.ResultJSON))
		decoder.UseNumber()
		if decoder.Decode(&result) != nil || result == nil {
			return nil
		}
	}
	textBill := task.Type == "canvas_text" && (stringValue(result["fundsState"]) == "" || !studioValidDecimal(stringValue(result["settledPoints"])))
	mediaFailure := task.Status == model.TaskStatusFailed && task.PlatformGenerationRequest != "" && strings.Contains(task.Error, "媒体请求失败")
	if !textBill && !mediaFailure {
		return nil
	}
	if last, err := time.Parse(time.RFC3339, stringValue(result["receiptReadAt"])); err == nil && time.Since(last) < time.Minute {
		return nil
	}
	ctx, err := s.taskSiteContext(ctx, task)
	if err != nil {
		return err
	}
	execution, err := s.repo.StudioExecution(task.UserID, task.ID)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(execution.AuthorizationEncrypted, encryptedSettingPrefix) {
		return nil
	}
	authorization, err := s.decryptSettingSecret(execution.AuthorizationEncrypted)
	if err != nil {
		return err
	}
	auth := platformclient.ExecutionContext{Authorization: authorization}
	message, diagnostic := task.Error, task.ExecutionDiagnosticJSON
	if textBill {
		var envelope studioExecutionEnvelope
		if err := s.decryptStudioValue(execution.EnvelopeEncrypted, &envelope); err != nil {
			return err
		}
		if envelope.Task.ID != task.ID || envelope.Task.UserID != task.UserID || envelope.Product != task.PlatformProduct || envelope.RequestID == "" {
			return nil
		}
		reply, err := s.studioGateway(ctx).Client.RecoverText(ctx, auth, envelope.RequestID)
		if err != nil {
			return err
		}
		bill := reply.Data
		fingerprint := fmt.Sprintf("%x", sha256.Sum256(append([]byte(envelope.Selection.Protocol+"\x00"), envelope.Body...)))
		if bill.Version != "oceanway.text-request.v1" || bill.RequestID != envelope.RequestID || bill.TaskID == "" || bill.Protocol != envelope.Selection.Protocol || bill.Fingerprint != fingerprint {
			return nil
		}
		switch bill.FundsState {
		case "settled", "released":
			if studioValidDecimal(bill.SettledPoints) && (bill.FundsState != "released" || bill.SettledPoints == "0") {
				result["fundsState"], result["settledPoints"] = bill.FundsState, bill.SettledPoints
			}
		case "pending":
			result["fundsState"] = "pending"
		}
	} else {
		g, err := s.studioGateway(ctx).Client.GetMediaGeneration(ctx, platformclient.MediaGenerationAuth{Execution: &auth}, task.PlatformGenerationRequest)
		if err != nil {
			return err
		}
		if g.RequestID != task.PlatformGenerationRequest || g.Error == nil || g.ExecutionState != "failed" && g.ExecutionState != "rejected" && g.ExecutionState != "cancelled" {
			return nil
		}
		// Keep execution/retry facts unchanged; only refine the public reason.
		var d model.TaskExecutionDiagnostic
		if json.Unmarshal([]byte(task.ExecutionDiagnosticJSON), &d) != nil || d.Code != g.Error.Code {
			return nil
		}
		message, _ = studioMediaFailureDiagnostic(task.ID, g.Error, d.TaskSubmitted)
		d.SafeMessage = message
		raw, _ := json.Marshal(d)
		diagnostic = string(raw)
	}
	result["receiptReadAt"] = time.Now().UTC().Format(time.RFC3339)
	raw, err := json.Marshal(result)
	if err != nil {
		return err
	}
	changed, err := s.repo.SaveStudioTaskReceipt(task, string(raw), message, diagnostic)
	if err != nil {
		return err
	}
	if changed {
		task.ResultJSON, task.Error, task.ExecutionDiagnosticJSON = string(raw), message, diagnostic
	}
	return nil
}
