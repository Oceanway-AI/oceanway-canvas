package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type DramaSegmentPromptsCommandRequest struct {
	CommandID                  string                      `json:"commandId"`
	PreviewID                  string                      `json:"previewId,omitempty"`
	ExpectedProductionRevision *int64                      `json:"expectedProductionRevision"`
	ExpectedEpisodeRevision    *int64                      `json:"expectedEpisodeRevision"`
	Segments                   []int                       `json:"segments"`
	ExpectedSegments           []DramaActionSegmentVersion `json:"expectedSegments"`
	DispatchPolicy             string                      `json:"dispatchPolicy"`
}
type DramaEpisodeRewriteCommandRequest struct {
	RewriteDramaEpisodeRequest
	CommandID                  string `json:"commandId"`
	PreviewID                  string `json:"previewId,omitempty"`
	ExpectedProductionRevision *int64 `json:"expectedProductionRevision"`
	DispatchPolicy             string `json:"dispatchPolicy"`
}
type DramaTextCommandAccepted struct {
	Queued          int                 `json:"queued"`
	JobIDs          []string            `json:"jobIds"`
	EpisodeRevision int64               `json:"episodeRevision"`
	Command         DramaCommandReceipt `json:"command"`
}
type dramaTextCommandResult struct {
	JobIDs          []string `json:"jobIds"`
	EpisodeRevision int64    `json:"episodeRevision"`
	DispatchPolicy  string   `json:"dispatchPolicy"`
}

func dramaTextCommandView(row *model.DramaCommand, replayed bool) (DramaTextCommandAccepted, error) {
	if err := readDramaCommandRejection(row); err != nil {
		return DramaTextCommandAccepted{}, err
	}
	var result dramaTextCommandResult
	if json.Unmarshal([]byte(row.ResultJSON), &result) != nil || result.JobIDs == nil {
		return DramaTextCommandAccepted{}, NewAppError(500, "文字操作回执无法读取")
	}
	return DramaTextCommandAccepted{Queued: len(result.JobIDs), JobIDs: result.JobIDs, EpisodeRevision: result.EpisodeRevision, Command: dramaCommandView(row, replayed)}, nil
}

func dramaTextPreconditions(policy string, productionRevision, episodeRevision *int64) error {
	if policy != DramaDispatchSelectedOnly {
		return BadAuthRequest("文字重写仅支持明确选中的范围")
	}
	if productionRevision == nil || episodeRevision == nil || *productionRevision < 0 || *episodeRevision < 0 {
		err := NewAppError(http.StatusPreconditionRequired, "文字重写需要作品和分集读取版本")
		err.Reason = "drama_precondition_required"
		return err
	}
	return nil
}

func (s *Service) beginDramaTextCommand(ctx context.Context, session platformclient.SessionContext, owner, projectID, episodeID, commandID, operation string, input any) (dramaCommandScope, model.DramaCommand, *model.DramaCommand, bool, error) {
	scope, err := s.studioDramaCommandScope(ctx, session, owner)
	if err != nil {
		return scope, model.DramaCommand{}, nil, false, err
	}
	if _, _, err = s.dramaForUser(owner, projectID); err != nil {
		return scope, model.DramaCommand{}, nil, false, err
	}
	intent, err := newDramaCommandIntent(scope, commandID, operation, projectID+"/"+episodeID, input)
	if err != nil {
		return scope, intent, nil, false, err
	}
	intent.ProjectID = projectID
	row, replayed, err := s.lookupDramaCommandIntent(ctx, intent)
	return scope, intent, row, replayed, dramaCommandError(err)
}

func (s *Service) prepareDramaTextCommand(ctx context.Context, scope dramaCommandScope, projectID string) (*model.DramaProduction, error) {
	if !s.StudioDramaRunBudgetEnabled() {
		return nil, NewAppError(503, "整剧预算文字制作尚未开放")
	}
	_, p, err := s.dramaForUser(scope.Owner, projectID)
	if err != nil {
		return nil, err
	}
	if p.Status == model.DramaStatusDraft {
		return nil, BadAuthRequest("请先开始制作并绑定整剧预算")
	}
	a, err := s.readStudioDramaAuthority(scope.Owner, projectID)
	if err != nil {
		return nil, err
	}
	if err = validateDramaTextAuthority(a, scope); err != nil {
		return nil, err
	}
	b, err := s.StudioDramaBudget(ctx, scope.Owner, projectID)
	if err != nil {
		return nil, err
	}
	if strings.Trim(b.RemainingPoints, "0.") == "" {
		return nil, dramaRunBudgetExhaustedError()
	}
	return p, nil
}

func validateDramaTextAuthority(a *studioDramaAuthority, scope dramaCommandScope) error {
	if a.Expires <= time.Now().Unix() || a.BudgetID == "" || a.Payer != scope.Owner || a.Workspace != scope.Workspace || a.Product != scope.Product && !(a.Product == "" && scope.Product == "studio") {
		return Forbidden("原作品预算授权不可用或不属于当前空间")
	}
	return nil
}

func (s *Service) lockDramaTextCommand(repo *repository.Repository, scope dramaCommandScope, projectID string) (*model.DramaProduction, error) {
	if err := repo.LockStudioDramaBudget(scope.Owner, projectID); err != nil {
		if errors.Is(err, repository.ErrTaskStateConflict) {
			return nil, Forbidden("原作品预算授权已结束")
		}
		return nil, err
	}
	root, err := repo.StudioExecution(scope.Owner, projectID)
	if err != nil {
		return nil, err
	}
	var a studioDramaAuthority
	if s.decryptStudioValue(root.EnvelopeEncrypted, &a) != nil {
		return nil, Forbidden("原作品预算授权无法读取")
	}
	if err = validateDramaTextAuthority(&a, scope); err != nil {
		return nil, err
	}
	if _, err = repo.DramaProductionStatusForUpdate(projectID); err != nil {
		return nil, err
	}
	p, err := repo.DramaProduction(projectID)
	if err != nil {
		return nil, err
	}
	if p.Status == model.DramaStatusDraft {
		return nil, BadAuthRequest("请先开始制作")
	}
	if p.PauseReason == "run_budget_exhausted" {
		return nil, dramaRunBudgetExhaustedError()
	}
	return p, nil
}

func dramaTextOutcome(repo *repository.Repository, projectID, episodeID string, jobs []model.DramaJob) (repository.DramaCommandOutcome, error) {
	episode, err := repo.DramaEpisode(projectID, episodeID)
	if err != nil {
		return repository.DramaCommandOutcome{}, err
	}
	result := dramaTextCommandResult{JobIDs: make([]string, 0, len(jobs)), EpisodeRevision: episode.Revision, DispatchPolicy: DramaDispatchSelectedOnly}
	for _, job := range jobs {
		result.JobIDs = append(result.JobIDs, job.ID)
	}
	raw, err := json.Marshal(result)
	return repository.DramaCommandOutcome{ProjectID: projectID, State: model.DramaCommandAccepted, ResultJSON: string(raw)}, err
}

func (s *Service) RequestStudioDramaSegmentPromptsCommand(ctx context.Context, session platformclient.SessionContext, owner, projectID, episodeID string, req DramaSegmentPromptsCommandRequest) (out DramaTextCommandAccepted, failure error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	scope, intent, row, replayed, err := s.beginDramaTextCommand(ctx, session, owner, projectID, episodeID, req.CommandID, "segment.prompts", req)
	if err != nil {
		return DramaTextCommandAccepted{}, err
	}
	if replayed {
		return dramaTextCommandView(row, true)
	}
	defer func() {
		if failure != nil {
			recoveryCtx, recoveryCancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer recoveryCancel()
			if saved, replay, e := s.settleDramaCommandRejection(recoveryCtx, intent, failure); e == nil {
				out, failure = dramaTextCommandView(saved, replay)
			} else {
				failure = e
			}
		}
	}()
	previewRequest := promptCommandPreviewRequest(episodeID, req)
	prepared, err := s.prepareDramaTextAction(ctx, scope, projectID, previewRequest)
	if err != nil {
		return out, err
	}
	if err := s.validateDramaTextPreview(scope, projectID, req.PreviewID, previewRequest, prepared); err != nil {
		return out, err
	}
	if err := s.extendStudioDramaModels(owner, projectID, map[string][]DramaModelChoice{"text": {prepared.Steps.Prompt.Model}}); err != nil {
		return out, err
	}
	indexes, step, checks := prepared.Indexes, prepared.Steps.Prompt, prepared.Checks
	row, replayed, err = s.repo.WithContext(ctx).ApplyDramaCommand(intent, func(repo *repository.Repository) (repository.DramaCommandOutcome, error) {
		fresh, err := s.lockDramaTextCommand(repo, scope, projectID)
		if err != nil {
			return repository.DramaCommandOutcome{}, err
		}
		var jobs []model.DramaJob
		err = repo.WithDramaEditRevisions(projectID, checks, func(tx *repository.Repository) error {
			if err := validateLockedDramaTextModels(tx, s, scope.Owner, projectID, prepared); err != nil {
				return err
			}
			episode, err := tx.DramaEpisode(projectID, episodeID)
			if err != nil {
				return err
			}
			shots, err := tx.DramaShots(episodeID)
			if err != nil {
				return err
			}
			known := map[int]bool{}
			for _, shot := range shots {
				known[shot.SegmentIndex] = true
			}
			for _, v := range req.ExpectedSegments {
				segment, err := tx.DramaSegment(projectID, v.ID)
				if err != nil {
					return err
				}
				if segment.EpisodeID != episodeID || segment.SegmentIndex != v.Index || !known[v.Index] {
					return dramaPreviewStale()
				}
				if mediaBusyStatus(segment.PromptStatus) {
					return dramaEpisodeRewriteBusy()
				}
			}
			jobs, err = queueDramaSegmentWorkTransaction(tx, fresh, episode, indexes, model.DramaJobSegmentPrompt, nil, false, DramaDispatchSelectedOnly, step)
			return err
		})
		if err != nil {
			return repository.DramaCommandOutcome{}, dramaEditRevisionError(projectID, err)
		}
		return dramaTextOutcome(repo, projectID, episodeID, jobs)
	})
	if err != nil {
		return DramaTextCommandAccepted{}, dramaCommandError(err)
	}
	s.wakeDramaScheduler()
	return dramaTextCommandView(row, replayed)
}

func (s *Service) RewriteStudioDramaEpisodeCommand(ctx context.Context, session platformclient.SessionContext, owner, projectID, episodeID string, req DramaEpisodeRewriteCommandRequest) (out DramaTextCommandAccepted, failure error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	scope, intent, row, replayed, err := s.beginDramaTextCommand(ctx, session, owner, projectID, episodeID, req.CommandID, "episode.rewrite", req)
	if err != nil {
		return DramaTextCommandAccepted{}, err
	}
	if replayed {
		return dramaTextCommandView(row, true)
	}
	defer func() {
		if failure != nil {
			recoveryCtx, recoveryCancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer recoveryCancel()
			if saved, replay, e := s.settleDramaCommandRejection(recoveryCtx, intent, failure); e == nil {
				out, failure = dramaTextCommandView(saved, replay)
			} else {
				failure = e
			}
		}
	}()
	previewRequest := rewriteCommandPreviewRequest(episodeID, req)
	prepared, err := s.prepareDramaTextAction(ctx, scope, projectID, previewRequest)
	if err != nil {
		return out, err
	}
	if err := s.validateDramaTextPreview(scope, projectID, req.PreviewID, previewRequest, prepared); err != nil {
		return out, err
	}
	choices := []DramaModelChoice{prepared.Steps.Prompt.Model}
	if prepared.Steps.Script != nil {
		choices = append(choices, prepared.Steps.Script.Model)
	}
	if err := s.extendStudioDramaModels(owner, projectID, map[string][]DramaModelChoice{"text": choices}); err != nil {
		return out, err
	}
	steps := prepared.Steps
	row, replayed, err = s.repo.WithContext(ctx).ApplyDramaCommand(intent, func(repo *repository.Repository) (repository.DramaCommandOutcome, error) {
		if _, err := s.lockDramaTextCommand(repo, scope, projectID); err != nil {
			return repository.DramaCommandOutcome{}, err
		}
		var jobs []model.DramaJob
		checks := prepared.Checks
		err := repo.WithDramaEditRevisions(projectID, checks, func(tx *repository.Repository) error {
			if err := validateLockedDramaTextModels(tx, s, scope.Owner, projectID, prepared); err != nil {
				return err
			}
			episode, err := tx.DramaEpisode(projectID, episodeID)
			if err != nil {
				return err
			}
			jobs, err = queueDramaEpisodeRewriteTransaction(tx, episode, steps, true)
			return err
		})
		if err != nil {
			return repository.DramaCommandOutcome{}, dramaEditRevisionError(projectID, err)
		}
		return dramaTextOutcome(repo, projectID, episodeID, jobs)
	})
	if err != nil {
		return DramaTextCommandAccepted{}, dramaCommandError(err)
	}
	s.wakeDramaScheduler()
	return dramaTextCommandView(row, replayed)
}
