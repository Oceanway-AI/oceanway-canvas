package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"yingce/backend/internal/service"
)

// RegisterWorkspaceProjectRoutes is shared by the three site shells. Site is a
// directory filter only; every object is authorized by the current owner.
func RegisterWorkspaceProjectRoutes(r *gin.RouterGroup, svc *service.Service) {
	r.GET("/workspace/assets/:assetId/usage", dramaRoute(svc, 0, func(c *gin.Context, user string) (any, error) {
		limit, err := parsePositiveQueryInt(c.Query("limit"), 8)
		if err != nil {
			return nil, service.BadAuthRequest("素材查询范围无效")
		}
		page, err := svc.WorkspaceMaterialUsage(user, c.Param("assetId"), c.Query("cursor"), limit)
		if service.IsProjectNotFound(err) {
			return nil, service.NotFound("素材不存在或无权访问")
		}
		return page, err
	}))
	r.GET("/workspace/projects", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		limit, err := parsePositiveQueryInt(c.Query("limit"), 30)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		page, err := svc.WorkspaceProjects(user.ID, c.Query("site"), c.Query("type"), c.Query("query"), c.Query("cursor"), limit)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, page)
	})
	r.POST("/workspace/projects", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8<<10)
		var req service.CreateWorkspaceProjectRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		project, err := svc.CreateWorkspaceProject(user.ID, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, project)
	})
	r.GET("/workspace/projects/:id", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		detail, err := svc.WorkspaceProjectDetail(user.ID, c.Param("id"))
		if service.IsProjectNotFound(err) {
			err = service.NotFound("项目不存在或无权访问")
		}
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, detail)
	})
	r.POST("/workspace/projects/:id/canvases", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8<<10)
		var req service.CreateWorkspaceProjectCanvasRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		document, err := svc.CreateWorkspaceProjectCanvas(user.ID, c.Param("id"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, document)
	})
}
