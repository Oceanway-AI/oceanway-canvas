package handler

import (
	"github.com/gin-gonic/gin"
	"yingce/backend/internal/service"
)

// Shared project content and associations reuse the original owner checks.
// Workflow execution routes are registered separately behind their paid gate.
func registerStudioProjectReads(api *gin.RouterGroup, svc *service.Service) {
	registerProjectUnitRoutes(api, svc)
	registerProjectAssetLinkRoute(api, svc)
	api.DELETE("/projects/:id/assets/:assetId", dramaRoute(svc, 0, func(c *gin.Context, user string) (any, error) {
		err := svc.RemoveWorkspaceReference(user, c.Param("id"), c.Param("assetId"))
		if service.IsProjectNotFound(err) {
			return nil, service.NotFound("项目或素材不存在或无权访问")
		}
		return gin.H{"id": c.Param("assetId")}, err
	}))
	api.GET("/projects", dramaRoute(svc, 0, func(c *gin.Context, user string) (any, error) {
		rawPage, hasPage := c.GetQuery("page")
		rawSize, hasSize := c.GetQuery("pageSize")
		if !hasPage && !hasSize {
			rows, err := svc.ListProjects(user)
			return gin.H{"projects": rows}, err
		}
		page, err := parsePositiveQueryInt(rawPage, 1)
		if err != nil {
			return nil, service.BadAuthRequest("页码无效")
		}
		size, err := parsePositiveQueryInt(rawSize, 50)
		if err != nil || size > 100 {
			return nil, service.BadAuthRequest("每页数量无效")
		}
		return svc.ListProjectsPage(user, page, size)
	}))
	api.GET("/projects/:id", dramaRoute(svc, 0, func(c *gin.Context, user string) (any, error) {
		detail, err := svc.ProjectDetail(user, c.Param("id"))
		if service.IsProjectNotFound(err) {
			return nil, service.NotFound("项目不存在或无权访问")
		}
		return detail, err
	}))
}
