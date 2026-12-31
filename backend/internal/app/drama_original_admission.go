package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// A paused read of an accepted generation or an archive is not an admission
// ambiguity. No amount of elapsed time or absence establishes non-execution.
func unacceptedDramaMedia(t *model.Task) bool {
	return t.PlatformProduct == model.ProjectHomeDrama && t.Provider == "platform" && t.ProjectID != "" && t.PlatformWorkspaceID == "" &&
		(t.Type == "canvas_image" || t.Type == "canvas_video") && t.PlatformGenerationRequest == "studio-"+t.ID &&
		t.PlatformRevision == 0 && !t.PlatformProjectionPending && t.ProviderRequestID == "" && t.ResultJSON == "" && t.MediaRecoveryJSON == ""
}

func pausedDramaAdmission(t *model.Task) bool {
	if t.Status != model.TaskStatusRunning || !unacceptedDramaMedia(t) {
		return false
	}
	d := taskExecutionDiagnostic(t)
	return d != nil && d.OriginalQueryPaused && d.SubmissionOutcome == "unknown" && !d.TaskSubmitted && d.DiagnosticID == t.ID
}

// Only an explicit new user command may replace these durable pre-admission
// refusals. They have no native task and do not synthesize a release receipt.
func dramaAdmissionRefusalCode(t *model.Task) string {
	if t.Status != model.TaskStatusFailed || !unacceptedDramaMedia(t) {
		return ""
	}
	d := taskExecutionDiagnostic(t)
	if d == nil || d.DiagnosticID != t.ID || d.Phase != "admission_rejected" || d.SubmissionOutcome != "rejected" || d.TaskSubmitted {
		return ""
	}
	return d.Code
}

func dramaAdmissionAllowsManualRetry(t *model.Task) bool {
	code := dramaAdmissionRefusalCode(t)
	return code == "admission_closed" || code == "run_quote_unavailable"
}

type dramaAdmission struct {
	scope            dramaCommandScope
	project, job, id string
	command          platformclient.MediaCommand
	auth             platformclient.MediaGenerationAuth
	expires          int64
	lease            time.Time
	root, child      model.StudioExecution
	attempt          int
}

type dramaAdmissionResult struct {
	providerID string
	refusal    *platformclient.MediaFailure
}

func admissionChanged() error {
	return NewAppError(409, "原请求或授权已变化，或正在核对，请刷新任务详情")
}

// Validate the current binding twice, before the call and on receipt. A
// reassigned job, replaced grant or expired lease makes a late reply inert.
func (s *Service) updateDramaAdmission(ctx context.Context, a *dramaAdmission, result *dramaAdmissionResult) error {
	release, err := s.lockDramaSchedule(a.project)
	if err != nil {
		return err
	}
	defer release()
	err = s.repo.WithContext(ctx).Transaction(func(repo *repository.Repository) error {
		root, e := repo.LockDramaCommandBudgetRoot(a.scope.Owner, a.project)
		if e != nil {
			return e
		}
		var budget studioDramaAuthority
		if root.State != "drama" || root.Released || s.decryptStudioValue(root.EnvelopeEncrypted, &budget) != nil ||
			budget.BudgetID == "" || budget.StartID == "" || root.CommandID != "drama:"+budget.StartID || budget.Expires <= 0 ||
			budget.Payer != a.scope.Owner || budget.Product != a.scope.Product || budget.Workspace != a.scope.Workspace {
			return Forbidden("原作品预算授权与当前身份或空间不符")
		}
		project, e := repo.LockProjectForUser(a.scope.Owner, a.project)
		if e != nil {
			return e
		}
		if project.Type != model.ProjectTypeShortDrama || project.HomeSite != a.scope.Product || project.Status == model.ProjectStatusArchived || project.PlatformWorkspaceID != "" {
			return admissionChanged()
		}
		job, e := repo.LockDramaMediaJob(a.project, a.job, a.id)
		if e != nil {
			return e
		}
		if e = repo.LockDramaRetryTasks(a.scope.Owner, a.project, []string{a.id}); e != nil {
			return e
		}
		t, e := repo.TaskForUser(a.scope.Owner, a.id)
		if e != nil {
			return e
		}
		if t.ProjectID != a.project || !pausedDramaAdmission(t) || !(job.Kind == model.DramaJobCastImage && t.Type == "canvas_image" || job.Kind == model.DramaJobSegmentVideo && t.Type == "canvas_video") {
			return admissionChanged()
		}
		child, e := repo.StudioExecution(a.scope.Owner, t.ID)
		if e != nil {
			return e
		}
		// Native Drama children share the root budget. Released here means the
		// child owns no independent grant. It says nothing about held funds.
		if child.State != "generation_v1" || !child.Released || child.CommandID != t.PlatformGenerationRequest ||
			child.ResponseEncrypted != "" || child.AuthorizationEncrypted != root.AuthorizationEncrypted ||
			(child.DramaProjectID != "" && child.DramaProjectID != a.project) {
			return admissionChanged()
		}
		now := time.Now().UTC()
		if result != nil {
			if *root != a.root || *child != a.child || job.Attempt != a.attempt || t.Model != a.command.Model ||
				t.NextPollAt == nil || !t.NextPollAt.Equal(a.lease) || !a.lease.After(now) {
				return admissionChanged()
			}
			if result.providerID != "" {
				return repo.ResumeOriginalDramaMediaRead(t, job.ID, result.providerID)
			}
			if e = repo.SetDramaAdmissionLease(t, nil); e != nil {
				return e
			}
			if result.refusal == nil {
				return nil
			}
			if result.refusal.Code == "run_budget_exhausted" {
				if e = repo.UpdateDramaProduction(a.project, map[string]any{"status": model.DramaStatusWaiting, "pause_reason": "run_budget_exhausted"}); e != nil {
					return e
				}
			}
			message, diagnostic := studioAdmissionRejectionDiagnostic(t.ID, *result.refusal)
			return repo.RejectStudioGeneration(t, message, diagnostic)
		}
		if t.NextPollAt != nil && t.NextPollAt.After(now) {
			return admissionChanged()
		}
		grant, e := s.decryptSettingSecret(child.AuthorizationEncrypted)
		if e != nil || !strings.HasPrefix(grant, "exb_") {
			return Forbidden("缺少原作品的预算委托")
		}
		if s.decryptStudioValue(child.EnvelopeEncrypted, &a.command) != nil ||
			a.command.ProjectID != a.project || a.command.ProductTaskID != a.project || a.command.RequestID != child.CommandID ||
			a.command.Model != t.Model || a.command.WorkspaceID != "" ||
			a.command.ReceiptContract != platformclient.MediaTaskFundingReceiptV1 || a.command.Consumption == nil {
			return admissionChanged()
		}
		// persistAndSendDramaMedia hashes the command immediately before origin binding.
		intent := a.command
		intent.ProjectID = ""
		wire, e := json.Marshal(intent)
		if e != nil || fmt.Sprintf("%x", sha256.Sum256(wire)) != child.IntentHash {
			return admissionChanged()
		}
		a.auth = platformclient.MediaGenerationAuth{Execution: &platformclient.ExecutionContext{Authorization: grant}}
		a.expires = budget.Expires
		a.root, a.child, a.attempt = *root, *child, job.Attempt
		a.lease = now.Add(30 * time.Second).Truncate(time.Microsecond)
		return repo.SetDramaAdmissionLease(t, &a.lease)
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return admissionChanged()
	}
	return err
}

// ReconcileOriginalDramaMedia is only invoked by an explicit single-job check.
// No browser command, model, budget, or replacement request is accepted here.
func (s *Service) ReconcileOriginalDramaMedia(ctx context.Context, session platformclient.SessionContext, owner, project, job, id string) (string, error) {
	if !s.StudioDramaRunBudgetEnabled() || s.studioGateway(ctx) == nil || s.studioGateway(ctx).Product() != model.ProjectHomeDrama || session.Origin == "" {
		return "", Forbidden("请从短剧作品页面核对原请求")
	}
	if project == "" || job == "" || id == "" {
		return "", BadAuthRequest("缺少原作品、作业或任务标识")
	}
	scope, e := s.studioDramaCommandScope(ctx, session, owner)
	if e != nil {
		return "", e
	}
	if scope.Product != model.ProjectHomeDrama {
		return "", Forbidden("原请求所属站点不符")
	}
	a := dramaAdmission{scope: scope, project: project, job: job, id: id}
	if e = s.updateDramaAdmission(ctx, &a, nil); e != nil {
		return "", e
	}
	call, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	client := s.studioGateway(ctx).Client
	var g platformclient.MediaGeneration
	var err error
	// An expired original grant can only query its own historical receipt.
	// Platform checks revocation and ownership. Never renew or fall back to a session.
	if a.expires <= time.Now().Unix() {
		g, err = client.GetMediaGeneration(call, a.auth, a.command.RequestID)
	} else {
		g, err = client.ResolveDramaMediaAdmission(call, a.auth, a.command)
	}
	result := dramaAdmissionResult{refusal: studioAdmissionRefusal(a.command.RequestID, err)}
	state := "unresolved"
	switch {
	case err == nil && g.RequestID == a.command.RequestID && g.TaskID != "" && g.Revision > 0:
		// Never adopt outputs here. The normal GET path owns projection and settlement.
		state, result.providerID = "accepted", g.TaskID
	case result.refusal != nil:
		state = "rejected"
	}
	if e = s.updateDramaAdmission(ctx, &a, &result); e != nil {
		return "", e
	}
	return state, nil
}
