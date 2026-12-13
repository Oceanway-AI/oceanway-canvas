package app

import (
	"context"
	"errors"
	"slices"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

type SuiteProjectRef struct {
	OwnerProduct string `json:"ownerProduct"`
	WorkspaceID  string `json:"workspaceId"`
	ProjectID    string `json:"projectId"`
}

type SuiteProjectContext struct {
	Ref      SuiteProjectRef `json:"ref"`
	Title    string          `json:"title"`
	Revision int64           `json:"revision"`
	Actions  []string        `json:"actions"`
}

func (s *Service) SuiteEnabled() bool { return s.UsesPlatformIdentity() }

func (s *Service) suiteActorWorkspace(ctx context.Context, session platformclient.SessionContext, user *model.User, expected string) (string, *platformclient.Response, error) {
	if user == nil || !user.PlatformAuthenticated {
		return "", nil, Unauthorized("请登录 OceanWay 账号")
	}
	summary, response, err := s.studioPersonalAccount(ctx, session)
	if err != nil {
		return "", response, err
	}
	if s.studioUserID(summary.User.ID) != user.ID || summary.Workspace.Status != "active" || !slices.Contains(summary.Workspace.Actions, "workspace:read") || expected != "" && expected != summary.Workspace.ID {
		return "", response, Forbidden("当前账号无权访问此空间")
	}
	return summary.Workspace.ID, response, nil
}

// A project has one server-owned identity regardless of the site opening it.
func (s *Service) SuiteSourceContext(ctx context.Context, session platformclient.SessionContext, user *model.User, ref SuiteProjectRef) (*SuiteProjectContext, *platformclient.Response, error) {
	if user == nil || !user.PlatformAuthenticated {
		return nil, nil, Unauthorized("请登录 OceanWay 账号")
	}
	project, err := s.repo.WithContext(ctx).ProjectForUser(user.ID, ref.ProjectID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil, NotFound("项目不存在或无权访问")
	}
	if err != nil {
		return nil, nil, err
	}
	if ref.OwnerProduct != project.HomeSite || ref.WorkspaceID != project.PlatformWorkspaceID {
		return nil, nil, Forbidden("项目归属不匹配")
	}
	ctx, err = s.siteContext(ctx, project.HomeSite)
	if err != nil {
		return nil, nil, err
	}
	_, response, err := s.suiteActorWorkspace(ctx, session, user, project.PlatformWorkspaceID)
	if err != nil {
		return nil, response, err
	}
	revision := project.Revision
	if project.HomeSite == "commerce" {
		commerce, err := s.repo.WithContext(ctx).EcommerceProject(user.ID, project.ID)
		if err != nil {
			return nil, response, err
		}
		// Product confirmation uses the draft revision, independent of canvas changes.
		revision = commerce.Revision
	}
	return &SuiteProjectContext{Ref: ref, Title: project.Name, Revision: revision, Actions: []string{"project:read", "canvas:open", "canvas:create", "candidate:save", "slot:adopt"}}, response, nil
}
