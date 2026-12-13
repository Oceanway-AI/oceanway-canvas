package app

import (
	"context"
	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/model"
)

type SuiteCanvasAssetsRequest struct {
	CanvasID  string                  `json:"canvasId"`
	Resources []DramaCanvasAssetInput `json:"resources"`
}

// The same resources and Assets are used by every site. Preparing canvas nodes
// only adds explicit project references; it does not re-adopt or copy media.
func (s *Service) SuiteCanvasAssets(ctx context.Context, session platformclient.SessionContext, user *model.User, in SuiteCanvasAssetsRequest) (map[string]any, *platformclient.Response, error) {
	view, response, err := s.SuiteCanvasContext(ctx, session, user, in.CanvasID)
	if err != nil {
		return nil, response, err
	}
	if !view.Bound || view.Snapshot == nil || view.Snapshot.Ref.OwnerProduct != "drama" {
		return nil, response, Forbidden("请从影视项目画布选择素材")
	}
	result, err := s.DramaCanvasAssets(user.ID, view.Snapshot.Ref.ProjectID, DramaCanvasAssetsRequest{Resources: in.Resources})
	return result, response, err
}
