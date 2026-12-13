package handler

import (
	"context"
	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"github.com/gin-gonic/gin"
	"net/http"
	"strings"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platformintegration"
	"yingce/backend/internal/service"
)

func authorizeSuiteRoute(ctx context.Context, c *gin.Context, svc *service.Service, user *model.User) (*platformclient.Response, error) {
	path := c.FullPath()
	session := platformintegration.Session(c.Request)
	switch {
	case strings.Contains(path, "/tasks/:id") && !strings.HasSuffix(path, "/cancel"):
		return svc.AuthorizeSuiteTask(ctx, session, user, c.Param("id"), false)
	case strings.HasSuffix(path, "/tasks/by-command/:command"):
		return svc.AuthorizeSuiteTask(ctx, session, user, c.Param("command"), true)
	case strings.Contains(path, "/canvas-projects/:id"):
		return svc.AuthorizeSuiteCanvas(ctx, session, user, c.Param("id"))
	case strings.Contains(path, "/agent/runs/:id") && !strings.HasSuffix(path, "/cancel"):
		return svc.AuthorizeSuiteAgentHistory(ctx, session, user, "run", c.Param("id"))
	case strings.Contains(path, "/agent/conversations/:id"):
		return svc.AuthorizeSuiteAgentHistory(ctx, session, user, "conversation", c.Param("id"))
	case strings.HasSuffix(path, "/agent/conversations"):
		return svc.AuthorizeSuiteAgentHistory(ctx, session, user, "canvas", c.Query("canvasId"))
	case strings.HasSuffix(path, "/agent/profile") && c.Request.Method == http.MethodGet && c.Query("canvasId") != "":
		return svc.AuthorizeSuiteCanvas(ctx, session, user, c.Query("canvasId"))
	}
	return nil, nil
}

func authorizeSuiteCanvasWrite(c *gin.Context, svc *service.Service, user *model.User, id string) bool {
	if !svc.UsesPlatformIdentity() || id == "" {
		return true
	}
	response, err := svc.AuthorizeSuiteCanvas(c.Request.Context(), platformintegration.Session(c.Request), user, id)
	if response != nil {
		response.AppendCookies(c.Writer.Header())
	}
	if err != nil {
		failService(c, err)
		return false
	}
	return true
}
