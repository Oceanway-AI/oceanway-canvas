package app

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/model"
)

var errStudioGenerationReadDeferred = errors.New("original generation query deferred")

// Reconcile only the original request. Repeated absence or transport failure is
// not an authoritative rejection or a zero bill; retain the original IDs and
// running state while stopping automatic network queries after a bounded window.
func (s *Service) queryStudioGenerationReceipt(ctx context.Context, task *model.Task, auth platformclient.MediaGenerationAuth) (platformclient.MediaGeneration, error) {
	ctx, siteErr := s.taskSiteContext(ctx, task)
	if siteErr != nil {
		return platformclient.MediaGeneration{}, siteErr
	}
	claimed, err := s.repo.ClaimStudioGenerationRead(task, time.Now())
	if err != nil {
		return platformclient.MediaGeneration{}, err
	}
	if !claimed {
		return platformclient.MediaGeneration{}, errStudioGenerationReadDeferred
	}
	call, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	g, readErr := s.studioGateway(ctx).Client.GetMediaGeneration(call, auth, task.PlatformGenerationRequest)
	now := time.Now()
	var d model.TaskExecutionDiagnostic
	_ = json.Unmarshal([]byte(task.ExecutionDiagnosticJSON), &d)
	if readErr == nil {
		// Projection clears the submission diagnostic when the revision advances;
		// a healthy unchanged receipt must also reset consecutive query failures.
		d.OriginalQueryFailures, d.OriginalQuerySince, d.OriginalQueryPaused = 0, nil, false
		delay := max(2*time.Second, time.Duration(g.RetryAfterMS)*time.Millisecond)
		next := now.Add(delay)
		diagnostic := ""
		if d.Code != "" && d.Code != "media_original_query_unavailable" {
			raw, _ := json.Marshal(d)
			diagnostic = string(raw)
		}
		if err := s.repo.FinishStudioGenerationRead(task, diagnostic, "", &next); err != nil {
			return g, err
		}
		return g, nil
	}
	// Structured admission refusals are handled by the existing authoritative
	// rejection path. Generic 404/5xx responses cannot finalize an execution.
	var rejection *platformclient.MediaGenerationError
	if errors.As(readErr, &rejection) && rejection.RejectedBeforeDispatch && rejection.Failure != nil {
		return g, readErr
	}
	if d.Code == "" {
		d = model.TaskExecutionDiagnostic{Code: "media_original_query_unavailable", Phase: "reconciliation", TaskSubmitted: task.PlatformRevision > 0, SubmissionOutcome: "unknown", RetryClass: "recover_original", DiagnosticID: task.ID}
	}
	d.OriginalQueryFailures++
	if d.OriginalQuerySince == nil {
		since := now
		if d.SubmissionOutcome == "unknown" && task.PlatformRevision == 0 && task.StartedAt != nil && task.StartedAt.Before(since) {
			since = *task.StartedAt
		}
		d.OriginalQuerySince = &since
	}
	d.OriginalQueryPaused = d.OriginalQueryFailures >= 10 || now.Sub(*d.OriginalQuerySince) >= 10*time.Minute
	stage := "正在核对原生成请求"
	d.SafeMessage = "暂时无法确认原请求状态，稍后继续核对，请勿重复生成"
	var next *time.Time
	if d.OriginalQueryPaused {
		stage = "原请求状态待核对"
		d.SafeMessage = "原请求状态持续不可用，已暂停自动查询并保留原任务；需核对平台记录后恢复，请勿重复生成"
	} else {
		delay := min(2*time.Minute, 10*time.Second*time.Duration(1<<min(d.OriginalQueryFailures-1, 4)))
		at := now.Add(delay)
		next = &at
	}
	raw, err := json.Marshal(d)
	if err != nil {
		return g, err
	}
	if err := s.repo.FinishStudioGenerationRead(task, string(raw), stage, next); err != nil {
		return g, err
	}
	return g, readErr
}
