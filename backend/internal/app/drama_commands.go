package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type DramaCommandReceipt struct {
	CommandID   string          `json:"commandId"`
	ProjectID   string          `json:"projectId,omitempty"`
	Operation   string          `json:"operation"`
	State       string          `json:"state"`
	Product     string          `json:"product"`
	WorkspaceID string          `json:"workspaceId"`
	Replayed    bool            `json:"replayed"`
	CreatedAt   time.Time       `json:"createdAt"`
	Result      json.RawMessage `json:"result,omitempty"`
}

type DramaCommandSummary struct {
	DramaSummary
	Command DramaCommandReceipt `json:"command"`
}

type dramaCommandScope struct {
	Owner, Product, Workspace string
}

type dramaAgentCommandScopeKey struct{}

func dramaCommandError(err error) error {
	if errors.Is(err, repository.ErrDramaCommandIntentConflict) {
		failure := NewAppError(http.StatusConflict, "此操作编号已用于不同内容，请恢复原操作或为新操作创建新编号")
		failure.Reason = "drama_command_intent_conflict"
		return failure
	}
	if errors.Is(err, repository.ErrDramaCommandStateConflict) {
		failure := NewAppError(http.StatusConflict, "原操作状态正在核对，请读取原操作回执")
		failure.Reason = "drama_command_state_conflict"
		return failure
	}
	return err
}

func (s *Service) studioDramaCommandScope(ctx context.Context, session platformclient.SessionContext, owner string) (dramaCommandScope, error) {
	ctx = s.domainContext(ctx, "drama")
	// Only the runtime installs this after reloading its admitted root. Browsers
	// cannot supply it and no cookie or synthetic Platform session is created.
	if scope, ok := ctx.Value(dramaAgentCommandScopeKey{}).(dramaCommandScope); ok {
		if scope.Owner != owner || scope.Product != s.studioGateway(ctx).Product() || scope.Workspace == "" {
			return dramaCommandScope{}, Forbidden("作品执行身份已变化")
		}
		return scope, nil
	}
	if s.studioPlatform == nil || owner == "" {
		return dramaCommandScope{}, Unauthorized("请登录 OceanWay 账号")
	}
	workspace, _, err := s.StudioWorkspaceContext(ctx, session, &model.User{ID: owner, PlatformAuthenticated: true}, "", "", nil)
	if err != nil {
		return dramaCommandScope{}, err
	}
	if workspace.UserID != owner || workspace.WorkspaceKind != "personal" || !workspace.Supported || workspace.WorkspaceID == "" {
		return dramaCommandScope{}, Forbidden("当前空间不支持短剧制作，不能改用其他付款空间")
	}
	return dramaCommandScope{Owner: owner, Product: s.studioGateway(ctx).Product(), Workspace: workspace.WorkspaceID}, nil
}

func newDramaCommandIntent(scope dramaCommandScope, commandID, operation, targetID string, input any) (model.DramaCommand, error) {
	if !studioMaterialID.MatchString(commandID) || scope.Owner == "" || scope.Product == "" || scope.Workspace == "" {
		return model.DramaCommand{}, BadAuthRequest("缺少有效的操作编号或身份上下文")
	}
	inputJSON, err := json.Marshal(struct {
		Contract  int    `json:"contractVersion"`
		Owner     string `json:"owner"`
		Product   string `json:"product"`
		Workspace string `json:"workspace"`
		Operation string `json:"operation"`
		TargetID  string `json:"targetId"`
		Input     any    `json:"input"`
	}{1, scope.Owner, scope.Product, scope.Workspace, operation, targetID, input})
	if err != nil {
		return model.DramaCommand{}, err
	}
	key, err := json.Marshal([]string{scope.Owner, scope.Product, commandID})
	if err != nil {
		return model.DramaCommand{}, err
	}
	return model.DramaCommand{
		ID: fmt.Sprintf("%x", sha256.Sum256(key)), UserID: scope.Owner, Product: scope.Product,
		WorkspaceID: scope.Workspace, CommandID: commandID, Operation: operation,
		TargetID: targetID, IntentHash: fmt.Sprintf("%x", sha256.Sum256(inputJSON)), State: model.DramaCommandAdmitting,
	}, nil
}

func dramaCommandView(row *model.DramaCommand, replayed bool) DramaCommandReceipt {
	return DramaCommandReceipt{
		CommandID: row.CommandID, ProjectID: row.ProjectID, Operation: row.Operation,
		State: row.State, Product: row.Product, WorkspaceID: row.WorkspaceID,
		Replayed: replayed, CreatedAt: row.CreatedAt, Result: json.RawMessage(row.ResultJSON),
	}
}

func dramaCommandProjectOutcome(projectID string, revision int64, state string) repository.DramaCommandOutcome {
	// This receipt contains only stable domain IDs and a version, not script text,
	// model credentials, signed media links, or the execution authorization.
	result, _ := json.Marshal(struct {
		ProjectID          string `json:"projectId"`
		ProductionRevision int64  `json:"productionRevision"`
	}{projectID, revision})
	return repository.DramaCommandOutcome{ProjectID: projectID, State: state, ResultJSON: string(result)}
}

// SaveStudioDramaDraftCommand creates or replaces the original draft and commits
// its receipt in the same PG transaction. Empty draftID means first creation.
func (s *Service) SaveStudioDramaDraftCommand(ctx context.Context, session platformclient.SessionContext, owner, draftID string, req CreateDramaRequest) (DramaCommandSummary, error) {
	if req.Start {
		return DramaCommandSummary{}, BadAuthRequest("草稿保存不能启动制作")
	}
	if !studioMaterialID.MatchString(req.CommandID) {
		return DramaCommandSummary{}, BadAuthRequest("缺少本次保存操作编号")
	}
	scope, err := s.studioDramaCommandScope(ctx, session, owner)
	if err != nil {
		return DramaCommandSummary{}, err
	}
	return s.saveDramaDraftCommand(ctx, scope, draftID, req)
}

func (s *Service) saveDramaDraftCommand(ctx context.Context, scope dramaCommandScope, draftID string, req CreateDramaRequest) (DramaCommandSummary, error) {
	operation := "draft.create"
	if draftID != "" {
		operation = "draft.save"
	}
	intent, err := newDramaCommandIntent(scope, req.CommandID, operation, draftID, req)
	if err != nil {
		return DramaCommandSummary{}, err
	}
	intent.ProjectID = draftID
	var validationFailure error
	row, replayed, err := s.repo.WithContext(ctx).ApplyDramaCommand(intent, func(repo *repository.Repository) (repository.DramaCommandOutcome, error) {
		id := draftID
		if id == "" {
			id = studioTaskID(scope.Owner, scope.Product+":draft:"+req.CommandID)
		} else if req.ExpectedRevision == nil {
			failure := NewAppError(http.StatusPreconditionRequired, "保存草稿需要读取时的版本")
			failure.Reason = "drama_precondition_required"
			validationFailure = failure
			return repository.DramaCommandOutcome{}, failure
		}
		creation, e := s.prepareDramaCreation(scope.Owner, id, req)
		if e != nil {
			validationFailure = e
			return repository.DramaCommandOutcome{}, e
		}
		if draftID == "" {
			e = repo.CreateDramaProject(&creation.project, creation.chapters, &creation.production, creation.episodes...)
		} else {
			project, lookup := repo.ProjectForUser(scope.Owner, draftID)
			if lookup != nil {
				return repository.DramaCommandOutcome{}, dramaLookupError(lookup)
			}
			production, lookup := repo.DramaProduction(draftID)
			if lookup != nil || production.UserID != scope.Owner {
				if lookup == nil {
					lookup = gorm.ErrRecordNotFound
				}
				return repository.DramaCommandOutcome{}, dramaLookupError(lookup)
			}
			creation.project.CreatedAt, creation.production.CreatedAt = project.CreatedAt, production.CreatedAt
			e = repo.ReplaceDramaDraft(&creation.project, creation.chapters, &creation.production, creation.episodes, req.ExpectedRevision)
		}
		if errors.Is(e, repository.ErrProjectNameConflict) {
			e = dramaNameConflict()
		} else if errors.Is(e, repository.ErrDramaDraftStarted) {
			e = BadAuthRequest("作品已开始制作，不能再按草稿修改")
		} else {
			e = dramaEditRevisionError(id, e)
		}
		if e != nil {
			validationFailure = e
			return repository.DramaCommandOutcome{}, e
		}
		return dramaCommandProjectOutcome(id, creation.production.Revision, model.DramaCommandApplied), nil
	})
	if err != nil {
		if validationFailure != nil {
			settled, replayed, rejectErr := s.settleDramaCommandRejection(ctx, intent, validationFailure)
			if rejectErr == nil {
				return s.dramaCommandSummary(scope.Owner, settled, replayed)
			}
			return DramaCommandSummary{}, rejectErr
		}
		return DramaCommandSummary{}, dramaCommandError(err)
	}
	return s.dramaCommandSummary(scope.Owner, row, replayed)
}

func (s *Service) dramaCommandSummary(owner string, row *model.DramaCommand, replayed bool) (DramaCommandSummary, error) {
	if err := readDramaCommandRejection(row); err != nil {
		return DramaCommandSummary{}, err
	}
	summary, err := s.DramaSummary(owner, row.ProjectID)
	return DramaCommandSummary{DramaSummary: summary, Command: dramaCommandView(row, replayed)}, err
}

// StartStudioDramaCommand adds a business receipt to the existing EXB admission.
// An admitting row is safe to resume through StartStudioDrama's original command.
func (s *Service) StartStudioDramaCommand(ctx context.Context, session platformclient.SessionContext, owner, draftID string, req CreateDramaRequest) (out DramaCommandSummary, failure error) {
	if !req.Start || !studioMaterialID.MatchString(req.CommandID) {
		return DramaCommandSummary{}, BadAuthRequest("缺少有效的开工操作")
	}
	scope, err := s.studioDramaCommandScope(ctx, session, owner)
	if err != nil {
		return DramaCommandSummary{}, err
	}
	if draftID != "" {
		if _, _, err = s.dramaForUser(owner, draftID); err != nil {
			return DramaCommandSummary{}, err
		}
	}
	intent, err := newDramaCommandIntent(scope, req.CommandID, "production.start", draftID, req)
	if err != nil {
		return DramaCommandSummary{}, err
	}
	intent.ProjectID = draftID
	if row, replayed, err := s.lookupDramaCommandIntent(ctx, intent); err != nil {
		return DramaCommandSummary{}, err
	} else if replayed {
		return s.dramaCommandSummary(owner, row, true)
	}
	defer func() {
		if failure == nil {
			return
		}
		var appErr *AppError
		if !errors.As(failure, &appErr) || appErr.Status < 400 || appErr.Status >= 500 || appErr.Retryable {
			return
		}
		row, replayed, err := s.repo.WithContext(ctx).ApplyDramaCommand(intent, func(repo *repository.Repository) (repository.DramaCommandOutcome, error) {
			_, err := repo.StudioExecutionByCommand(owner, "drama:"+req.CommandID)
			if err == nil {
				return repository.DramaCommandOutcome{}, errDramaStartOutcomeUnknown
			}
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return repository.DramaCommandOutcome{}, err
			}
			raw, _ := json.Marshal(dramaCommandRejection{Status: appErr.Status, Reason: appErr.Reason, Message: appErr.Message})
			return repository.DramaCommandOutcome{ProjectID: draftID, State: model.DramaCommandRejected, ResultJSON: string(raw)}, nil
		})
		if errors.Is(err, errDramaStartOutcomeUnknown) {
			return
		}
		if err != nil {
			failure = WrapAppError(503, "原开工结果尚未确认，请核对原命令", err)
			return
		}
		out, failure = s.dramaCommandSummary(owner, row, replayed)
	}()
	if draftID != "" && req.ExpectedRevision == nil {
		failure := NewAppError(http.StatusPreconditionRequired, "从草稿开工需要读取时的版本")
		failure.Reason = "drama_precondition_required"
		return DramaCommandSummary{}, failure
	}
	summary, err := s.startStudioDrama(ctx, session, owner, draftID, req, &scope, &intent)
	if err != nil {
		return DramaCommandSummary{}, err
	}
	root, err := s.repo.StudioExecutionByCommand(owner, "drama:"+req.CommandID)
	if err != nil {
		return DramaCommandSummary{}, err
	}
	var authority studioDramaAuthority
	if s.decryptStudioValue(root.EnvelopeEncrypted, &authority) != nil || authority.Payer != owner || authority.Workspace != scope.Workspace || (authority.Product != "" && authority.Product != scope.Product) {
		return DramaCommandSummary{}, Forbidden("原开工请求不属于当前产品或付款空间")
	}
	row, _, err := s.repo.WithContext(ctx).CompleteDramaCommand(intent, dramaCommandProjectOutcome(summary.Project.ID, summary.Production.Revision, model.DramaCommandAccepted))
	if err != nil {
		return DramaCommandSummary{}, dramaCommandError(err)
	}
	return DramaCommandSummary{DramaSummary: summary, Command: dramaCommandView(row, false)}, nil
}

var errDramaStartOutcomeUnknown = errors.New("original drama admission exists")

func (s *Service) GetStudioDramaCommand(ctx context.Context, session platformclient.SessionContext, owner, commandID, projectID string) (DramaCommandReceipt, error) {
	if !studioMaterialID.MatchString(commandID) {
		return DramaCommandReceipt{}, BadAuthRequest("操作编号无效")
	}
	scope, err := s.studioDramaCommandScope(ctx, session, owner)
	if err != nil {
		return DramaCommandReceipt{}, err
	}
	return s.dramaCommandReceipt(ctx, scope, commandID, projectID)
}

func (s *Service) dramaCommandReceipt(ctx context.Context, scope dramaCommandScope, commandID, projectID string) (DramaCommandReceipt, error) {
	row, err := s.repo.WithContext(ctx).DramaCommand(scope.Owner, scope.Product, commandID)
	if err == nil {
		if row.WorkspaceID != scope.Workspace || projectID != "" && row.ProjectID != projectID && row.TargetID != projectID {
			return DramaCommandReceipt{}, NotFound("操作不存在或不属于当前空间")
		}
		if row.State != model.DramaCommandAdmitting {
			if row.ProjectID != "" && !(row.Operation == "project.delete" && row.State == model.DramaCommandApplied) && !(row.Operation == "production.start" && row.State == model.DramaCommandRejected) {
				if _, _, e := s.dramaForUser(scope.Owner, row.ProjectID); e != nil {
					return DramaCommandReceipt{}, e
				}
			}
			return dramaCommandView(row, true), nil
		}
		if row.Operation != "production.start" {
			return dramaCommandView(row, true), nil
		}
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return DramaCommandReceipt{}, err
	}
	// Old EXB starts and a commit-before-receipt crash can be read by the original
	// command even when Project has not been committed yet. This read never issues.
	root, err := s.repo.WithContext(ctx).StudioExecutionByCommand(scope.Owner, "drama:"+commandID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		if row != nil && row.ID != "" {
			return dramaCommandView(row, true), nil
		}
		return DramaCommandReceipt{}, NotFound("原操作尚未找到，请按原编号核对")
	}
	if err != nil {
		return DramaCommandReceipt{}, err
	}
	var authority studioDramaAuthority
	if s.decryptStudioValue(root.EnvelopeEncrypted, &authority) != nil || authority.StartID != commandID || authority.Payer != scope.Owner || authority.Workspace != scope.Workspace || authority.Product != scope.Product && !(authority.Product == "" && scope.Product == "studio") || projectID != "" && root.TaskID != projectID {
		return DramaCommandReceipt{}, NotFound("操作不存在或不属于当前空间")
	}
	state := model.DramaCommandAdmitting
	if root.State == "drama" {
		if _, _, e := s.dramaForUser(scope.Owner, root.TaskID); e != nil {
			return DramaCommandReceipt{}, e
		}
		state = model.DramaCommandAccepted
	} else if root.State == "drama_rejected" {
		var rejected dramaCommandRejection
		if s.decryptStudioValue(root.ResponseEncrypted, &rejected) != nil || rejected.Status != 409 || rejected.Reason != ReasonProjectNameConflict {
			return DramaCommandReceipt{}, NewAppError(503, "原操作拒绝记录暂时无法读取")
		}
		return studioDramaRejectedReceipt(root, rejected, scope, commandID), nil
	} else if root.State != "drama_admitting" && root.State != "drama_rejecting" {
		return DramaCommandReceipt{}, NotFound("不是可恢复的短剧开工请求")
	}
	return DramaCommandReceipt{CommandID: commandID, ProjectID: root.TaskID, Operation: "production.start", State: state, Product: scope.Product, WorkspaceID: scope.Workspace, Replayed: true, CreatedAt: root.CreatedAt}, nil
}
