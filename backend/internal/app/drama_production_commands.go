package app

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type DramaEpisodeVersion struct {
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
}

type ReleaseDramaMediaCommandRequest struct {
	ReleaseDramaMediaRequest
	CommandID                  string                `json:"commandId"`
	PreviewID                  string                `json:"previewId,omitempty"`
	ExpectedProductionRevision *int64                `json:"expectedProductionRevision"`
	ExpectedEpisodes           []DramaEpisodeVersion `json:"expectedEpisodes,omitempty"`
	DispatchPolicy             string                `json:"dispatchPolicy"`
}

type SetDramaModeCommandRequest struct {
	CommandID                  string                `json:"commandId"`
	ExpectedProductionRevision *int64                `json:"expectedProductionRevision"`
	DispatchPolicy             string                `json:"dispatchPolicy"`
	Mode                       string                `json:"mode"`
	EpisodeIDs                 []string              `json:"episodeIds,omitempty"`
	ExpectedEpisodes           []DramaEpisodeVersion `json:"expectedEpisodes,omitempty"`
}

type ApproveDramaEpisodeCommandRequest struct {
	ApproveDramaEpisodeRequest
	CommandID                  string `json:"commandId"`
	ExpectedProductionRevision *int64 `json:"expectedProductionRevision"`
	ExpectedEpisodeRevision    *int64 `json:"expectedEpisodeRevision"`
	DispatchPolicy             string `json:"dispatchPolicy"`
}

type dramaProductionCommandResult struct {
	Target           string                      `json:"target"`
	EpisodeIDs       []string                    `json:"episodeIds"`
	JobIDs           []string                    `json:"jobIds"`
	TaskIDs          []string                    `json:"taskIds,omitempty"`
	DispatchPolicy   string                      `json:"dispatchPolicy"`
	ResumesProject   bool                        `json:"resumesProject"`
	NoOp             bool                        `json:"noOp"`
	Status           string                      `json:"status"`
	Revision         int64                       `json:"revision"`
	CastIDs          []string                    `json:"castIds,omitempty"`
	Skipped          []DramaActionDependency     `json:"skipped,omitempty"`
	Failed           []DramaActionDependency     `json:"failed,omitempty"`
	AffectedSegments []DramaActionSegmentVersion `json:"affectedSegments,omitempty"`
	changed          bool
}

// The command, domain mutation and durable queue commit together. The schedule
// lease also prevents a planner snapshot from undoing a concurrent pause.
func (s *Service) applyStudioDramaProductionCommand(ctx context.Context, session platformclient.SessionContext, owner, projectID, commandID, operation, target string, request any, revision *int64, fn func(*repository.Repository, *model.DramaProduction, *model.StudioExecution, dramaCommandScope) (dramaProductionCommandResult, error), prepare ...func(dramaCommandScope) error) (DramaCommandReceipt, error) {
	scope, err := s.studioDramaCommandScope(ctx, session, owner)
	if err != nil {
		return DramaCommandReceipt{}, err
	}
	if _, _, err := s.dramaForUser(owner, projectID); err != nil {
		return DramaCommandReceipt{}, err
	}
	intent, err := newDramaCommandIntent(scope, commandID, operation, target, request)
	if err != nil {
		return DramaCommandReceipt{}, err
	}
	intent.ProjectID = projectID
	if row, replayed, err := s.lookupDramaCommandIntent(ctx, intent); err != nil {
		return DramaCommandReceipt{}, err
	} else if replayed {
		return dramaCommandView(row, true), readDramaCommandRejection(row)
	}
	for _, preflight := range prepare {
		if err := preflight(scope); err != nil {
			row, replayed, err := s.settleDramaCommandRejection(ctx, intent, err)
			if err != nil {
				return DramaCommandReceipt{}, err
			}
			return dramaCommandView(row, replayed), readDramaCommandRejection(row)
		}
	}
	release, err := s.lockDramaSchedule(projectID)
	if err != nil {
		return DramaCommandReceipt{}, err
	}
	defer release()
	var callbackFailure error
	row, replayed, err := s.repo.WithContext(ctx).ApplyDramaCommand(intent, func(repo *repository.Repository) (outcome repository.DramaCommandOutcome, callbackErr error) {
		defer func() { callbackFailure = callbackErr }()
		if revision == nil {
			return outcome, NewAppError(428, "请提供作品读取版本")
		}
		root, err := repo.LockDramaCommandBudgetRoot(owner, projectID)
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return outcome, err
		}
		var result dramaProductionCommandResult
		err = repo.WithDramaEditRevisions(projectID, []repository.DramaRevisionCheck{{Kind: "production", ID: projectID, Expected: revision}}, func(tx *repository.Repository) error {
			p, err := tx.DramaProduction(projectID)
			if err != nil {
				return err
			}
			if p.Status == model.DramaStatusDraft {
				return BadAuthRequest("请先开始制作并确认整剧预算")
			}
			result, err = fn(tx, p, root, scope)
			if err != nil {
				return err
			}
			current, err := tx.DramaProduction(projectID)
			if err != nil {
				return err
			}
			result.Status, result.Revision, result.NoOp = current.Status, current.Revision, !result.changed
			return nil
		})
		if err != nil {
			return outcome, dramaEditRevisionError(projectID, err)
		}
		raw, err := json.Marshal(result)
		return repository.DramaCommandOutcome{ProjectID: projectID, State: model.DramaCommandApplied, ResultJSON: string(raw)}, err
	})
	if err != nil && callbackFailure != nil {
		row, replayed, err = s.settleDramaCommandRejection(ctx, intent, callbackFailure)
	}
	if err != nil {
		return DramaCommandReceipt{}, dramaCommandError(err)
	}
	if err := readDramaCommandRejection(row); err != nil {
		return DramaCommandReceipt{}, err
	}
	s.wakeDramaScheduler()
	return dramaCommandView(row, replayed), nil
}

func (s *Service) requireDramaCommandBudget(root *model.StudioExecution, scope dramaCommandScope, p *model.DramaProduction) error {
	if !s.StudioDramaRunBudgetEnabled() {
		return NewAppError(503, "整剧预算制作尚未开放")
	}
	if root == nil || root.State != "drama" || root.Released {
		return NewAppError(409, "原作品执行授权已结束，不能恢复收费作业")
	}
	var a studioDramaAuthority
	if s.decryptStudioValue(root.EnvelopeEncrypted, &a) != nil || a.BudgetID == "" || a.Expires <= time.Now().Unix() || a.Payer != scope.Owner || a.Workspace != scope.Workspace || a.Product != "" && a.Product != scope.Product {
		return Forbidden("原作品预算授权与当前身份或空间不符，不能恢复收费作业")
	}
	if p.PauseReason == "run_budget_exhausted" {
		return dramaRunBudgetExhaustedError()
	}
	return nil
}

func resumeDramaCommand(repo *repository.Repository, p *model.DramaProduction) error {
	if p.Status == model.DramaStatusRunning {
		return nil
	}
	fields := map[string]any{"status": model.DramaStatusRunning, "pause_reason": "", "draft_json": ""}
	if p.Status == model.DramaStatusCompleted {
		fields["stage"] = model.DramaStageProduce
	}
	return repo.UpdateDramaProduction(p.ProjectID, fields)
}

func (s *Service) SetStudioDramaModeCommand(ctx context.Context, session platformclient.SessionContext, owner, projectID string, req SetDramaModeCommandRequest) (DramaCommandReceipt, error) {
	return s.applyStudioDramaProductionCommand(ctx, session, owner, projectID, req.CommandID, "production.mode", projectID, req, req.ExpectedProductionRevision, func(repo *repository.Repository, p *model.DramaProduction, root *model.StudioExecution, scope dramaCommandScope) (dramaProductionCommandResult, error) {
		result := dramaProductionCommandResult{Target: "project", EpisodeIDs: []string{}, JobIDs: []string{}, DispatchPolicy: DramaDispatchSelectedOnly}
		if req.Mode != DramaMediaAuto && req.Mode != DramaMediaManual {
			return result, BadAuthRequest("请选择分步制作或全自动")
		}
		settings := parseDramaSettings(p.SettingsJSON)
		if req.Mode == DramaMediaAuto {
			if !s.StudioNativePaidEnabled() {
				return result, Forbidden("当前环境未开放制作执行")
			}
			if len(req.EpisodeIDs) == 0 {
				return result, BadAuthRequest("请明确选择本次自动制作的分集")
			}
			ids, _, err := prepareDramaReleaseTargets(repo, p, ReleaseDramaMediaCommandRequest{ReleaseDramaMediaRequest: ReleaseDramaMediaRequest{Target: "assets", EpisodeIDs: req.EpisodeIDs}, ExpectedEpisodes: req.ExpectedEpisodes, DispatchPolicy: DramaDispatchSelectedOnly})
			if err != nil {
				return result, err
			}
			if err := s.requireDramaCommandBudget(root, scope, p); err != nil {
				return result, err
			}
			settings.AutoEpisodeIDs, result.EpisodeIDs = ids, ids
			if err := repo.PermitQueuedDramaEpisodeJobs(projectID, ids); err != nil {
				return result, err
			}
		} else {
			settings.AutoEpisodeIDs = nil
		}
		settings.MediaMode, settings.ReviewMode = req.Mode, DramaReviewAuto
		fields := map[string]any{"settings_json": encodeDramaSettings(settings)}
		if req.Mode == DramaMediaAuto {
			fields["status"], fields["pause_reason"] = model.DramaStatusRunning, ""
			if p.Status == model.DramaStatusCompleted {
				fields["stage"] = model.DramaStageProduce
			}
		} else {
			// Accepted work and its child jobs finish; the planner cannot enter a new stage.
			if p.Status == model.DramaStatusRunning && p.PlanDone && p.Stage != model.DramaStageBible {
				fields["status"] = model.DramaStatusWaiting
			}
		}
		result.changed = true
		return result, repo.UpdateDramaProduction(projectID, fields)
	})
}

func (s *Service) ApproveStudioDramaEpisodeCommand(ctx context.Context, session platformclient.SessionContext, owner, projectID, episodeID string, req ApproveDramaEpisodeCommandRequest) (DramaCommandReceipt, error) {
	return s.applyStudioDramaProductionCommand(ctx, session, owner, projectID, req.CommandID, "episode.approve", episodeID, req, req.ExpectedProductionRevision, func(repo *repository.Repository, p *model.DramaProduction, root *model.StudioExecution, scope dramaCommandScope) (dramaProductionCommandResult, error) {
		result := dramaProductionCommandResult{Target: "episode", EpisodeIDs: []string{episodeID}, JobIDs: []string{}, DispatchPolicy: req.DispatchPolicy}
		if req.DispatchPolicy != DramaDispatchResumeProject {
			return result, BadAuthRequest("确认审阅需要明确恢复整剧后续制作")
		}
		if req.ExpectedEpisodeRevision == nil {
			return result, NewAppError(428, "请提供本集读取版本")
		}
		err := repo.WithDramaEditRevisions(projectID, []repository.DramaRevisionCheck{{Kind: "episode", ID: episodeID, Expected: req.ExpectedEpisodeRevision}}, func(tx *repository.Repository) error {
			episode, err := tx.DramaEpisode(projectID, episodeID)
			if err != nil {
				return err
			}
			if req.UseExistingPrompts && (req.Revision == nil || *req.Revision != episode.Revision || !episode.RewriteReviewRequired) {
				return BadAuthRequest("沿用现有提示词需要重写失败的当前版本")
			}
			settings := parseDramaSettings(p.SettingsJSON)
			if episode.RewriteReviewRequired {
				if err := approveEpisodeRewriteWithRepository(tx, episode, req.ApproveDramaEpisodeRequest); err != nil {
					return err
				}
			} else if settings.ReviewMode == DramaReviewSample {
				if episode.Number != 1 || episode.Stage != model.DramaEpisodeDone || episode.FinalResourceID == "" || episode.FinalStale {
					return BadAuthRequest("样片完成后才能确认样片")
				}
				if p.SampleApproved {
					return nil
				}
				if err := tx.UpdateDramaProduction(projectID, map[string]any{"sample_approved": true}); err != nil {
					return err
				}
			} else {
				if settings.ReviewMode != DramaReviewEvery {
					return BadAuthRequest("本集当前不在等待审阅")
				}
				if episode.Approved {
					return nil
				}
				if episode.Stage != model.DramaEpisodeReview {
					return BadAuthRequest("本集当前不在等待审阅")
				}
				segments, err := tx.DramaSegments(episodeID)
				if err != nil {
					return err
				}
				if len(segments) == 0 {
					return BadAuthRequest("尚无视频提示词")
				}
				for _, segment := range segments {
					if !dramaPromptReady(segment) {
						return BadAuthRequest("所有剧情段视频提示词就绪后才能确认")
					}
				}
				if err := tx.UpdateDramaEpisodeUser(episodeID, map[string]any{"approved": true, "stage": model.DramaEpisodeVideo}); err != nil {
					return err
				}
			}
			result.changed = true
			return nil
		})
		if err != nil || !result.changed {
			return result, err
		}
		if err := s.requireDramaCommandBudget(root, scope, p); err != nil {
			return result, err
		}
		result.ResumesProject = p.Status != model.DramaStatusRunning
		return result, resumeDramaCommand(repo, p)
	})
}

func (s *Service) ReleaseStudioDramaMediaCommand(ctx context.Context, session platformclient.SessionContext, owner, projectID string, req ReleaseDramaMediaCommandRequest) (DramaCommandReceipt, error) {
	var preview *dramaActionPrepared
	return s.applyStudioDramaProductionCommand(ctx, session, owner, projectID, req.CommandID, "media.release", projectID, req, req.ExpectedProductionRevision, func(repo *repository.Repository, p *model.DramaProduction, root *model.StudioExecution, scope dramaCommandScope) (dramaProductionCommandResult, error) {
		var result dramaProductionCommandResult
		if preview == nil {
			return result, dramaPreviewStale()
		}
		err := repo.WithDramaEditRevisions(projectID, preview.Checks, func(tx *repository.Repository) error {
			var err error
			result, err = s.applyPreparedDramaRelease(tx, p, root, scope, req, preview)
			return err
		})
		return result, err
	}, func(scope dramaCommandScope) error {
		request := releaseCommandPreviewRequest(req)
		var err error
		preview, err = s.prepareStudioDramaReleasePreview(ctx, session, scope, projectID, request)
		if err != nil {
			return err
		}
		return s.validateDramaAdoptionPreview(scope, projectID, req.PreviewID, request, preview)
	})
}

func (s *Service) applyPreparedDramaRelease(repo *repository.Repository, p *model.DramaProduction, root *model.StudioExecution, scope dramaCommandScope, req ReleaseDramaMediaCommandRequest, preview *dramaActionPrepared) (dramaProductionCommandResult, error) {
	projectID := p.ProjectID
	ids, policy, err := prepareDramaReleaseTargets(repo, p, req)
	result := dramaProductionCommandResult{Target: req.Target, DispatchPolicy: policy, EpisodeIDs: ids, JobIDs: []string{}}
	if err != nil {
		return result, err
	}
	plan, err := prepareDramaReleasedScope(repo, p, ids, dramaReleaseOptions{AllAssets: req.Target == "all", AssetsOnly: req.Target == "assets", StoryboardsOnly: req.Target == "storyboards", Paused: dramaScopedInactive(p.Status, policy), RetryFailed: true})
	if err != nil {
		return result, err
	}
	current, err := s.dramaBatchSnapshotHash(repo, scope.Owner, projectID)
	if err != nil {
		return result, err
	}
	if preview == nil || current != preview.SourceHash {
		return result, dramaPreviewStale()
	}
	result.changed = plan.changed() || policy == DramaDispatchResumeProject && p.Status == model.DramaStatusWaiting
	if !result.changed {
		return result, nil
	}
	if err := s.requireDramaCommandBudget(root, scope, p); err != nil {
		return result, err
	}
	if err := bindDramaReleaseQuotedJobs(plan, preview.Bindings); err != nil {
		return result, err
	}
	jobs, _, err := applyDramaReleasedScope(repo, p, plan)
	if err != nil {
		return result, err
	}
	result.JobIDs = jobs
	if policy == DramaDispatchResumeProject {
		result.ResumesProject = p.Status != model.DramaStatusRunning
		return result, resumeDramaCommand(repo, p)
	}
	if len(jobs) > 0 && p.Status == model.DramaStatusCompleted {
		return result, repo.UpdateDramaProduction(projectID, map[string]any{"status": model.DramaStatusWaiting, "stage": model.DramaStageProduce, "pause_reason": dramaLocalEditPauseReason})
	}
	return result, nil
}
