package handler

import (
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"yingce/backend/internal/app"
	"yingce/backend/internal/platformintegration"
	"yingce/backend/internal/service"
)

func registerRecreationLibrary(g *gin.RouterGroup, svc *service.Service) {
	g.GET("/runs", func(c *gin.Context) {
		u, e := currentUser(c, svc)
		if e != nil {
			failService(c, e)
			return
		}
		rows, e := svc.RecreationRuns(u.ID)
		if e != nil {
			failService(c, e)
			return
		}
		ok(c, rows)
	})
	g.POST("/runs/:command/resume", func(c *gin.Context) {
		u, e := currentUser(c, svc)
		if e != nil {
			failService(c, e)
			return
		}
		policy, available := loadRuntimePolicy(c, svc)
		if !available || !enforceRateLimit(c, "tasks:"+u.ID, policy.Request.TaskCreatePerMinute, time.Minute) {
			return
		}
		var input struct {
			Mute  []string `json:"retryWithoutAudioTaskIds"`
			Video string   `json:"video"`
			Tasks []string `json:"retryVideoTaskIds"`
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
		if c.ShouldBindJSON(&input) != nil {
			failService(c, service.BadAuthRequest("请选择要重试的失败片段"))
			return
		}
		state, e := svc.ResumeRecreation(u, platformintegration.Session(c.Request), c.Param("command"), input.Mute, input.Video, input.Tasks)
		if e != nil {
			failService(c, e)
			return
		}
		ok(c, state)
	})
	g.Match([]string{"GET", "PUT"}, "/drafts/page", func(c *gin.Context) {
		u, e := currentUser(c, svc)
		if e != nil {
			failService(c, e)
			return
		}
		var data json.RawMessage
		if c.Request.Method == "PUT" {
			data, e = io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 128<<10))
			if e != nil || !json.Valid(data) {
				failService(c, service.BadAuthRequest("草稿无效"))
				return
			}
		}
		res, e := svc.RecreationDraft(u.ID, data)
		if e != nil {
			failService(c, e)
			return
		}
		ok(c, map[string]any{"draft": res})
	})
	for _, kind := range []string{"templates", "styles"} {
		g.GET("/"+kind, func(c *gin.Context) {
			if _, err := currentUser(c, svc); err != nil {
				failService(c, err)
				return
			}
			rows, err := app.RecreationCatalog(kind)
			if err != nil {
				failService(c, err)
				return
			}
			ok(c, rows)
		})
	}
	g.GET("/library/:hash", func(c *gin.Context) {
		if _, err := currentUser(c, svc); err != nil {
			failService(c, err)
			return
		}
		file, mime, err := app.RecreationCatalogMedia(c.Param("hash"))
		if err != nil {
			failService(c, err)
			return
		}
		c.Header("Content-Type", mime)
		c.Header("Cache-Control", "private, max-age=86400")
		c.Header("X-Content-Type-Options", "nosniff")
		c.File(file)
	})
}
