package app

import (
	"context"
	"errors"
	"net/http"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

type SuiteCanvasContext struct {
	Bound    bool                  `json:"bound"`
	Snapshot *SuiteProjectSnapshot `json:"snapshot,omitempty"`
}

func (s *Service) SuiteCanvasContext(ctx context.Context, session platformclient.SessionContext, user *model.User, id string) (SuiteCanvasContext, *platformclient.Response, error) {
	out := SuiteCanvasContext{}
	if user == nil || !user.PlatformAuthenticated {
		return out, nil, Unauthorized("请登录 OceanWay 账号")
	}
	canvas, err := s.repo.WithContext(ctx).CanvasProjectForUser(user.ID, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return out, nil, nil
	}
	if err != nil {
		return out, nil, err
	}
	if canvas.ProjectID == "" {
		return out, nil, nil
	}
	project, err := s.repo.WithContext(ctx).ProjectForUser(user.ID, canvas.ProjectID)
	if err != nil {
		return out, nil, NotFound("画布所属项目不存在或无权访问")
	}
	if project.HomeSite != "drama" && project.HomeSite != "commerce" {
		return out, nil, nil
	}
	ref := SuiteProjectRef{OwnerProduct: project.HomeSite, WorkspaceID: project.PlatformWorkspaceID, ProjectID: project.ID}
	snapshot, response, err := s.SuiteSourceSnapshot(ctx, session, user, ref)
	if err != nil {
		return out, response, err
	}
	out.Bound, out.Snapshot = true, snapshot
	return out, response, nil
}

func (s *Service) AuthorizeSuiteCanvas(ctx context.Context, session platformclient.SessionContext, user *model.User, id string) (*platformclient.Response, error) {
	_, response, err := s.SuiteCanvasContext(ctx, session, user, id)
	return response, err
}

func (s *Service) AuthorizeSuiteAgentHistory(ctx context.Context, session platformclient.SessionContext, user *model.User, kind, id string) (*platformclient.Response, error) {
	if user == nil || !user.PlatformAuthenticated {
		return nil, Unauthorized("请登录 OceanWay 账号")
	}
	ids, err := s.repo.WithContext(ctx).SuiteAgentCanvasIDs(user.ID, kind, id)
	if err != nil {
		return nil, err
	}
	if kind == "canvas" && id != "" {
		ids = append(ids, id)
	}
	response := &platformclient.Response{Header: http.Header{}}
	seen := map[string]bool{}
	for _, canvas := range ids {
		if seen[canvas] {
			continue
		}
		seen[canvas] = true
		next, err := s.AuthorizeSuiteCanvas(ctx, session, user, canvas)
		if next != nil {
			next.AppendCookies(response.Header)
		}
		if err != nil {
			return response, err
		}
	}
	return response, nil
}
