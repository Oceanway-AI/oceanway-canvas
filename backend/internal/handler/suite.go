package handler

import (
	"encoding/json"
	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"github.com/gin-gonic/gin"
	"io"
	"net/http"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platformintegration"
	"yingce/backend/internal/service"
)

func bindSuiteJSON(c *gin.Context, target any) error {
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if decoder.Decode(target) != nil || decoder.Decode(new(any)) != io.EOF {
		return service.BadAuthRequest("项目请求字段无效")
	}
	return nil
}

func suiteRoute(svc *service.Service, fn func(*gin.Context, *model.User, platformclient.SessionContext) (any, *platformclient.Response, error)) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 32<<10)
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		result, response, err := fn(c, user, platformintegration.Session(c.Request))
		if response != nil {
			response.AppendCookies(c.Writer.Header())
		}
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	}
}

func registerSuiteRoutes(api *gin.RouterGroup, svc *service.Service) {
	registerSuiteCandidateRoutes(api, svc)
	api.GET("/suite/canvases/:id", suiteRoute(svc, func(c *gin.Context, u *model.User, session platformclient.SessionContext) (any, *platformclient.Response, error) {
		return svc.SuiteCanvasContext(c.Request.Context(), session, u, c.Param("id"))
	}))
	api.GET("/suite/projects/:id", suiteRoute(svc, func(c *gin.Context, u *model.User, session platformclient.SessionContext) (any, *platformclient.Response, error) {
		return svc.SuiteLocalProject(c.Request.Context(), session, u, c.Param("id"))
	}))
	api.POST("/suite/projects/:id/enable-product", suiteRoute(svc, func(c *gin.Context, u *model.User, session platformclient.SessionContext) (any, *platformclient.Response, error) {
		var req struct {
			Revision int64 `json:"revision"`
		}
		if err := bindSuiteJSON(c, &req); err != nil {
			return nil, nil, err
		}
		return svc.SuiteEnableCommerceProduct(c.Request.Context(), session, u, c.Param("id"), req.Revision)
	}))
	api.POST("/suite/canvas-assets", suiteRoute(svc, func(c *gin.Context, u *model.User, session platformclient.SessionContext) (any, *platformclient.Response, error) {
		var req service.SuiteCanvasAssetsRequest
		if err := bindSuiteJSON(c, &req); err != nil {
			return nil, nil, err
		}
		return svc.SuiteCanvasAssets(c.Request.Context(), session, u, req)
	}))
}
