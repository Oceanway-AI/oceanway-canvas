package handler

import (
	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"github.com/gin-gonic/gin"
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

func registerSuiteCandidateRoutes(api *gin.RouterGroup, svc *service.Service) {
	api.POST("/suite/candidates", suiteRoute(svc, func(c *gin.Context, user *model.User, session platformclient.SessionContext) (any, *platformclient.Response, error) {
		var in service.SuiteSaveCandidateRequest
		if err := bindSuiteJSON(c, &in); err != nil {
			return nil, nil, err
		}
		return svc.SuiteSaveCandidate(c.Request.Context(), session, user, in)
	}))
	api.GET("/suite/canvases/:id/candidates", suiteRoute(svc, func(c *gin.Context, user *model.User, session platformclient.SessionContext) (any, *platformclient.Response, error) {
		return svc.SuiteCanvasCandidates(c.Request.Context(), session, user, c.Param("id"))
	}))
	api.GET("/suite/projects/:id/candidates", suiteRoute(svc, func(c *gin.Context, user *model.User, session platformclient.SessionContext) (any, *platformclient.Response, error) {
		return svc.SuiteSourceCandidates(c.Request.Context(), session, user, c.Param("id"))
	}))
	api.POST("/suite/projects/:id/adoptions", suiteRoute(svc, func(c *gin.Context, user *model.User, session platformclient.SessionContext) (any, *platformclient.Response, error) {
		var in service.SuiteAdoptCandidateRequest
		if err := bindSuiteJSON(c, &in); err != nil {
			return nil, nil, err
		}
		return svc.SuiteAdoptCandidate(c.Request.Context(), session, user, c.Param("id"), in)
	}))
}
