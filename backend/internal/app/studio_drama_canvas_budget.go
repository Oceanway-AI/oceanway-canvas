package app

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platformintegration"
	"yingce/backend/internal/repository"
)

type studioDramaCanvasBudget struct {
	ProjectID string
	CanvasID  string
	Authority *studioDramaAuthority
}

func dramaCanvasBudgetUnavailable() error {
	e := NewAppError(409, "此短剧精修画布必须使用原整剧预算，当前授权或工具合同不可用")
	e.Reason = "drama_canvas_budget_unavailable"
	return e
}

func (s *Service) studioDramaCanvasBudget(ctx context.Context, owner, canvasID string, session *platformclient.SessionContext) (*studioDramaCanvasBudget, error) {
	ctx = s.domainContext(ctx, "drama")
	if canvasID == "" {
		return nil, nil
	}
	canvas, err := s.repo.CanvasProjectForUser(owner, canvasID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		if _, lookup := s.repo.CanvasWorkspaceID(canvasID); lookup == nil {
			return nil, NotFound("画布不存在或无权访问")
		} else if !errors.Is(lookup, gorm.ErrRecordNotFound) {
			return nil, lookup
		}
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if canvas.ProjectID == "" {
		return nil, nil
	}
	if canvas.PlatformWorkspaceID != "" {
		return nil, Forbidden("当前作品仅支持个人空间")
	}
	budget, err := s.studioDramaProjectBudget(ctx, owner, canvas.ProjectID, session, false)
	if budget != nil {
		budget.CanvasID = canvasID
	}
	return budget, err
}

func (s *Service) studioDramaProjectBudget(ctx context.Context, owner, projectID string, session *platformclient.SessionContext, conversation bool) (*studioDramaCanvasBudget, error) {
	ctx = s.domainContext(ctx, "drama")
	production, err := s.repo.DramaProduction(projectID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if production.UserID != owner {
		return nil, Forbidden("画布与短剧作品的归属不一致")
	}
	if _, _, err = s.dramaForUser(owner, projectID); err != nil {
		return nil, err
	}
	if conversation && production.Status == model.DramaStatusDraft {
		return nil, nil
	}
	if !s.StudioDramaRunBudgetEnabled() {
		return nil, dramaCanvasBudgetUnavailable()
	}
	authority, err := s.readStudioDramaAuthority(owner, projectID)
	if err != nil {
		return nil, dramaCanvasBudgetUnavailable()
	}
	if authority.BudgetID == "" || authority.Payer != owner || authority.Expires <= time.Now().Unix() || authority.Product != s.studioGateway(ctx).Product() && !(authority.Product == "" && s.studioGateway(ctx).Product() == "studio") {
		return nil, dramaCanvasBudgetUnavailable()
	}
	if production.Status == model.DramaStatusDraft || production.PauseReason == "run_budget_exhausted" {
		return nil, dramaCanvasBudgetUnavailable()
	}
	if session != nil {
		scope, e := s.studioDramaCommandScope(ctx, *session, owner)
		if e != nil {
			return nil, e
		}
		if scope.Workspace != authority.Workspace || scope.Product != s.studioGateway(ctx).Product() {
			return nil, Forbidden("原短剧预算不属于当前付款空间")
		}
	}
	return &studioDramaCanvasBudget{ProjectID: projectID, Authority: authority}, nil
}

func (s *Service) studioAgentDramaBudget(ctx context.Context, owner string, req CloudAgentRequest, session *platformclient.SessionContext) (*studioDramaCanvasBudget, error) {
	if req.PageContext == nil {
		return s.studioDramaCanvasBudget(ctx, owner, req.CanvasID, session)
	}
	return s.studioDramaProjectBudget(ctx, owner, req.PageContext.ProjectID, session, true)
}

// Recovery uses the child's frozen root, not the canvas's possibly new project
// association. Ownership of the original Task is checked before calling here.
func (s *Service) studioGenerationAuth(task *model.Task, session platformclient.SessionContext) (platformclient.MediaGenerationAuth, error) {
	row, err := s.repo.StudioExecution(task.UserID, task.ID)
	if err != nil {
		return platformclient.MediaGenerationAuth{}, err
	}
	if row.DramaProjectID == "" {
		return platformclient.MediaGenerationAuth{Session: &session, WorkspaceID: task.PlatformWorkspaceID}, nil
	}
	grant, err := s.decryptSettingSecret(row.AuthorizationEncrypted)
	if err != nil || !strings.HasPrefix(grant, "exb_") {
		return platformclient.MediaGenerationAuth{}, dramaCanvasBudgetUnavailable()
	}
	return platformclient.MediaGenerationAuth{Execution: &platformclient.ExecutionContext{Authorization: grant}}, nil
}

func (s *Service) recoverStudioDramaCanvasMedia(ctx context.Context) {
	tasks, err := s.repo.StudioDramaCanvasMediaPending()
	if err != nil {
		return
	}
	for i := range tasks {
		if ctx.Err() != nil {
			return
		}
		task := &tasks[i]
		if wait := time.Duration(task.PlatformRetryAfterMS) * time.Millisecond; wait > 0 && time.Since(task.UpdatedAt) < wait {
			continue
		}
		call, cancel := context.WithTimeout(ctx, 10*time.Second)
		auth, e := s.studioGenerationAuth(task, platformclient.SessionContext{})
		if e == nil {
			g, readErr := s.readStudioGenerationReceipt(call, task, auth)
			if readErr == nil {
				_ = s.projectStudioGeneration(call, task, auth, g, &platformclient.Response{Header: make(http.Header)})
			} else {
				_, _ = s.studioGenerationRejection(task, readErr)
			}
		}
		cancel()
	}
}

func (s *Service) validateFrozenStudioDramaCanvasBudget(owner, canvasID, projectID string) error {
	var budget *studioDramaCanvasBudget
	var err error
	if canvasID == "" {
		budget, err = s.studioDramaProjectBudget(context.Background(), owner, projectID, nil, false)
	} else {
		budget, err = s.studioDramaCanvasBudget(context.Background(), owner, canvasID, nil)
	}
	if err != nil {
		return err
	}
	if budget == nil || budget.ProjectID != projectID {
		return dramaCanvasBudgetUnavailable()
	}
	return nil
}

func (s *Service) registerStudioDramaCanvasChild(budget *studioDramaCanvasBudget, owner string, fn func(*repository.Repository) error) error {
	return s.repo.WithStudioDramaCanvasBudget(owner, budget.CanvasID, budget.ProjectID, fn)
}

func (s *Service) bindStudioDramaCanvasModel(owner string, budget *studioDramaCanvasBudget, selected platformintegration.ModelSelection) error {
	if err := s.extendStudioDramaModels(owner, budget.ProjectID, map[string][]DramaModelChoice{selected.Kind: {{ChannelID: StudioPlatformChannelID, ModelKey: selected.Name}}}); err != nil {
		return err
	}
	authority, err := s.readStudioDramaAuthority(owner, budget.ProjectID)
	if err != nil {
		return err
	}
	if selected.Kind == "text" {
		stored, ok := authority.Models[selected.Name]
		if !ok || stored.Price.Version != selected.Price.Version || stored.Protocol != selected.Protocol {
			return dramaCanvasBudgetUnavailable()
		}
	} else {
		media, ok := authority.Media[selected.Name]
		if !ok {
			return dramaCanvasBudgetUnavailable()
		}
		found := false
		for _, v := range media.Variants {
			if v.ID == selected.ID && v.Price.Version == selected.Price.Version && v.GenerationV1 {
				found = true
				break
			}
		}
		if !found {
			return dramaCanvasBudgetUnavailable()
		}
	}
	budget.Authority = authority
	return nil
}

func (s *Service) validateStudioAgentDramaBudget(owner, canvasID string, root *model.StudioExecution) error {
	budget, err := s.studioDramaCanvasBudget(context.Background(), owner, canvasID, nil)
	if err != nil {
		return err
	}
	if budget == nil {
		if root.DramaProjectID != "" {
			return dramaCanvasBudgetUnavailable()
		}
		return nil
	}
	if root.DramaProjectID != budget.ProjectID {
		return dramaCanvasBudgetUnavailable()
	}
	return nil
}
