package app

import (
	"context"
	"errors"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platformintegration"
	"yingce/backend/internal/repository"
)

func NewSites(repo *repository.Repository, dataDir string, sites *platformintegration.Sites) (*Service, error) {
	if sites == nil || sites.Gateway("studio") == nil {
		return nil, errors.New("three site Platform configuration is required")
	}
	svc, err := NewStudio(repo, dataDir, sites.Gateway("studio"))
	if err != nil {
		return nil, err
	}
	svc.sites = sites
	return svc, nil
}

func (s *Service) studioGateway(ctx context.Context) *platformintegration.Gateway {
	if gateway := platformintegration.ContextGateway(ctx); gateway != nil {
		return gateway
	}
	return s.studioPlatform
}

func (s *Service) siteContext(ctx context.Context, product string) (context.Context, error) {
	if s.sites == nil {
		if s.studioPlatform == nil || product != s.studioPlatform.Product() {
			return ctx, NewAppError(503, "项目所属站点尚未配置")
		}
		return platformintegration.WithGateway(ctx, s.studioPlatform), nil
	}
	gateway := s.sites.Gateway(product)
	if gateway == nil {
		return ctx, NewAppError(503, "项目所属站点尚未配置")
	}
	return platformintegration.WithGateway(ctx, gateway), nil
}

func (s *Service) SiteURLs() map[string]string {
	if s.sites != nil {
		return s.sites.PublicURLs()
	}
	if s.studioPlatform == nil {
		return map[string]string{}
	}
	return map[string]string{s.studioPlatform.Product(): s.studioPlatform.PublicURL()}
}

func (s *Service) SiteProduct(ctx context.Context) string {
	if gateway := s.studioGateway(ctx); gateway != nil {
		return gateway.Product()
	}
	return ""
}

func (s *Service) CatalogSiteContext(ctx context.Context, user, canvasID string) (context.Context, error) {
	if canvasID != "" && !studioMaterialID.MatchString(canvasID) {
		return ctx, BadAuthRequest("画布标识无效")
	}
	return s.projectSiteContext(ctx, user, canvasID)
}

func (s *Service) domainContext(ctx context.Context, product string) context.Context {
	if s.sites != nil {
		return platformintegration.WithGateway(ctx, s.sites.Gateway(product))
	}
	return ctx
}

// Task.ProjectID can be a native canvas or a domain project. Resolve ownership
// from stored records; opening a Drama canvas in Studio does not reassign it.
func (s *Service) projectSiteContext(ctx context.Context, user, id string) (context.Context, error) {
	if id == "" || s.sites == nil {
		return ctx, nil
	}
	repo := s.repo.WithContext(ctx)
	project, err := repo.ProjectForUser(user, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		canvas, canvasErr := repo.CanvasProjectForUser(user, id)
		if errors.Is(canvasErr, gorm.ErrRecordNotFound) {
			return ctx, NotFound("项目或画布不存在或无权访问")
		}
		if canvasErr != nil {
			return ctx, canvasErr
		}
		if canvas.ProjectID == "" {
			return s.siteContext(ctx, model.ProjectHomeStudio)
		}
		project, err = repo.ProjectForUser(user, canvas.ProjectID)
	}
	if err != nil {
		return ctx, err
	}
	return s.siteContext(ctx, project.HomeSite)
}

func (s *Service) taskSiteContext(ctx context.Context, task *model.Task) (context.Context, error) {
	if task.PlatformProduct != "" {
		return s.siteContext(ctx, task.PlatformProduct)
	}
	if s.sites != nil {
		return ctx, NewAppError(409, "任务缺少所属站点，请重新创建任务")
	}
	return ctx, nil
}

func (s *Service) executionSiteContext(ctx context.Context, row *model.StudioExecution) (context.Context, error) {
	var envelope studioExecutionEnvelope
	if err := s.decryptStudioValue(row.EnvelopeEncrypted, &envelope); err != nil {
		return ctx, err
	}
	if envelope.Task.ID != "" {
		return s.storedProductContext(ctx, envelope.Product)
	}
	var authority studioDramaAuthority
	if err := s.decryptStudioValue(row.EnvelopeEncrypted, &authority); err != nil {
		return ctx, err
	}
	if authority.Product != "" {
		return s.siteContext(ctx, authority.Product)
	}
	if s.sites != nil {
		return ctx, NewAppError(409, "执行记录缺少所属站点")
	}
	return ctx, nil
}

func (s *Service) storedProductContext(ctx context.Context, product string) (context.Context, error) {
	if product == "" && s.sites == nil {
		return ctx, nil
	}
	return s.siteContext(ctx, product)
}
