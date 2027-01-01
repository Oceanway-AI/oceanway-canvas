package handler

import (
	"log/slog"
	"mime"
	"net/http"
	"strconv"

	"yingce/backend/internal/platformintegration"
	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

// dramaRoute 统一短剧接口的鉴权、请求体上限和响应封装；业务校验与归属检查全部在 service 内完成。
func dramaRoute(svc *service.Service, bodyLimit int64, fn func(c *gin.Context, userID string) (any, error)) gin.HandlerFunc {
	return func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		if err := validateDramaEditorContract(c); err != nil {
			failService(c, err)
			return
		}
		if svc.UsesPlatformIdentity() && c.Request.Method == http.MethodPost && c.GetHeader(dramaEditorContractHeader) != "1" {
			switch c.FullPath() {
			case "/api/dramas/:id/mode", "/api/dramas/:id/retry-failed", "/api/dramas/:id/retry-failed/:scope", "/api/dramas/:id/media/release":
				failService(c, service.NewAppError(http.StatusPreconditionRequired, "请使用当前制作命令并提供读取版本"))
				return
			}
		}
		if c.GetHeader(dramaEditorContractHeader) != "" && !svc.UsesPlatformIdentity() {
			failService(c, service.NewAppError(http.StatusNotImplemented, "当前实例未提供短剧受管编辑合同"))
			return
		}
		if bodyLimit > 0 {
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, bodyLimit)
		}
		data, err := fn(c, user.ID)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, data)
	}
}

// streamDramaArchive 在校验通过后才写响应头；写出中断（用户取消、存储读取失败）只记录日志，响应已开始无法再改状态码。
func streamDramaArchive(c *gin.Context, svc *service.Service, userID string, archive *service.DramaArchive) {
	c.Header("Content-Type", "application/zip")
	c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": archive.FileName}))
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)
	c.Writer.Flush()
	if err := svc.WriteDramaArchive(c.Request.Context(), userID, archive, c.Writer); err != nil {
		slog.Warn("drama archive download interrupted", "error", err)
	}
}

func bindDramaJSON(c *gin.Context, target any) error {
	if err := c.ShouldBindJSON(target); err != nil {
		return service.BadAuthRequest("请求格式错误")
	}
	return nil
}

func registerDramaRoutes(r *gin.RouterGroup, svc *service.Service) {
	registerDramaDataRoutes(r, svc)
	registerDramaEditRoutes(r, svc)
	registerDramaExecutionRoutes(r, svc)
}

func registerDramaDataRoutes(r *gin.RouterGroup, svc *service.Service) {
	r.POST("/dramas/:id/shots/:shotId/insert", dramaRoute(svc, 4<<10, func(c *gin.Context, userID string) (any, error) {
		if c.GetHeader(dramaEditorContractHeader) == "1" {
			var req service.DramaInsertShotCommandRequest
			if err := bindDramaJSON(c, &req); err != nil {
				return nil, err
			}
			return svc.InsertStudioDramaShotCommand(c.Request.Context(), platformintegration.Session(c.Request), userID, c.Param("id"), c.Param("shotId"), req)
		}
		var req service.InsertDramaShotRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		shot, err := svc.InsertDramaShot(userID, c.Param("id"), c.Param("shotId"), req)
		return gin.H{"shot": shot}, err
	}))
	r.POST("/dramas/:id/episodes/:episodeId/first-shot", dramaRoute(svc, 32<<10, func(c *gin.Context, userID string) (any, error) {
		var req service.DramaFirstShotCommandRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		result, err := svc.CreateStudioDramaFirstShotCommand(c.Request.Context(), platformintegration.Session(c.Request), userID, c.Param("id"), c.Param("episodeId"), req)
		if err != nil {
			return nil, err
		}
		return result, nil
	}))
	if svc.UsesPlatformIdentity() {
		r.GET("/dramas/commands/:commandId", dramaRoute(svc, 0, func(c *gin.Context, owner string) (any, error) {
			c.Header("Cache-Control", "private, no-store")
			return svc.GetStudioDramaCommand(c.Request.Context(), platformintegration.Session(c.Request), owner, c.Param("commandId"), c.Query("projectId"))
		}))
		// 只读估价也要转发浏览器真实 Origin，供 Platform 的价格预览 POST 校验。
		r.POST("/dramas/:id/remaining-estimate", dramaRoute(svc, 4<<10, func(c *gin.Context, owner string) (any, error) {
			c.Header("Cache-Control", "private, no-store")
			var req struct {
				Version string `json:"version" binding:"required"`
			}
			if err := bindDramaJSON(c, &req); err != nil {
				return nil, err
			}
			estimate, response, err := svc.StudioDramaRemainingEstimate(c.Request.Context(), platformintegration.Session(c.Request), owner, c.Param("id"), req.Version)
			response.AppendCookies(c.Writer.Header())
			return estimate, err
		}))
		r.GET("/dramas/:id/run-budget", dramaRoute(svc, 0, func(c *gin.Context, owner string) (any, error) {
			return svc.StudioDramaBudget(c.Request.Context(), owner, c.Param("id"))
		}))
	}
	registerDramaProductionReads(r, svc)
	r.GET("/dramas", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		page, err := parsePositiveQueryInt(c.Query("page"), 1)
		if err != nil {
			return nil, service.BadAuthRequest("页码无效")
		}
		pageSize, err := parsePositiveQueryInt(c.Query("pageSize"), 24)
		if err != nil || pageSize > 100 {
			return nil, service.BadAuthRequest("每页数量无效")
		}
		return svc.ListDramas(userID, service.DramaListRequest{Page: page, PageSize: pageSize, Query: c.Query("q"), Status: c.Query("status")})
	}))
	r.GET("/dramas/asset-schemes", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return svc.DramaAssetSchemes(), nil
	}))
	r.GET("/dramas/models", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		if svc.UsesPlatformIdentity() {
			catalog, _, response, err := svc.StudioDramaModels(c.Request.Context(), platformintegration.Session(c.Request), userID)
			response.AppendCookies(c.Writer.Header())
			return catalog, err
		}
		return svc.DramaModelCatalog(userID)
	}))
	r.POST("/dramas/estimate", dramaRoute(svc, 64<<10, func(c *gin.Context, userID string) (any, error) {
		var req service.DramaEstimateRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		if svc.UsesPlatformIdentity() {
			estimate, response, err := svc.StudioDramaEstimate(c.Request.Context(), platformintegration.Session(c.Request), userID, req)
			response.AppendCookies(c.Writer.Header())
			return estimate, err
		}
		return svc.EstimateDrama(userID, req)
	}))
	// 小说正文随创建请求一次提交；600 万字 UTF-8 约 18MB，留出 JSON 转义余量。保存草稿时还带一份原始正文，上限翻倍。
	r.POST("/dramas", dramaRoute(svc, 64<<20, func(c *gin.Context, userID string) (any, error) {
		var req service.CreateDramaRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		if c.GetHeader(dramaEditorContractHeader) == "1" && svc.UsesPlatformIdentity() {
			if err := dramaV1CommandRequired(req.CommandID, nil, false); err != nil {
				return nil, err
			}
			if req.Start {
				return svc.StartStudioDramaCommand(c.Request.Context(), platformintegration.Session(c.Request), userID, "", req)
			}
			return svc.SaveStudioDramaDraftCommand(c.Request.Context(), platformintegration.Session(c.Request), userID, "", req)
		}
		if req.Start && svc.UsesPlatformIdentity() {
			return svc.StartStudioDrama(c.Request.Context(), platformintegration.Session(c.Request), userID, "", req)
		}
		return svc.CreateDrama(userID, req)
	}))
	// 草稿：读取创建页表单，或整体替换（start=true 时替换后直接开工）；请求体同创建，另带一份原始正文。
	r.GET("/dramas/:id/draft", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return svc.DramaDraft(userID, c.Param("id"))
	}))
	r.PUT("/dramas/:id/draft", dramaRoute(svc, 64<<20, func(c *gin.Context, userID string) (any, error) {
		var req service.CreateDramaRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		if c.GetHeader(dramaEditorContractHeader) == "1" && svc.UsesPlatformIdentity() {
			if err := dramaV1CommandRequired(req.CommandID, req.ExpectedRevision, true); err != nil {
				return nil, err
			}
			if req.Start {
				return svc.StartStudioDramaCommand(c.Request.Context(), platformintegration.Session(c.Request), userID, c.Param("id"), req)
			}
			return svc.SaveStudioDramaDraftCommand(c.Request.Context(), platformintegration.Session(c.Request), userID, c.Param("id"), req)
		}
		if req.Start && svc.UsesPlatformIdentity() {
			return svc.StartStudioDrama(c.Request.Context(), platformintegration.Session(c.Request), userID, c.Param("id"), req)
		}
		return svc.SaveDramaDraft(userID, c.Param("id"), req)
	}))
	r.DELETE("/dramas/:id", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		if c.GetHeader(dramaEditorContractHeader) == "1" {
			revision, err := dramaOptionalRevisionQuery(c, "expectedProductionRevision")
			if err != nil {
				return nil, err
			}
			return svc.DeleteStudioDramaCommand(c.Request.Context(), platformintegration.Session(c.Request), userID, c.Param("id"), service.DeleteDramaCommandRequest{CommandID: c.Query("commandId"), ExpectedProductionRevision: revision})
		}
		return gin.H{"deleted": true}, svc.DeleteDrama(userID, c.Param("id"))
	}))
	r.GET("/dramas/:id", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return svc.DramaSummary(userID, c.Param("id"))
	}))
}

func registerDramaExecutionRoutes(r *gin.RouterGroup, svc *service.Service) {
	if svc.UsesPlatformIdentity() {
		r.POST("/dramas/:id/episodes/:episodeId/segments/:index/prompt-rewrite", dramaRoute(svc, 64<<10, func(c *gin.Context, userID string) (any, error) {
			index, err := strconv.Atoi(c.Param("index"))
			if err != nil || index < 0 {
				return nil, service.BadAuthRequest("剧情段序号无效")
			}
			var req service.DramaPromptCandidateRequest
			if err := bindDramaJSON(c, &req); err != nil {
				return nil, err
			}
			return svc.RequestStudioDramaPromptCandidate(c.Request.Context(), platformintegration.Session(c.Request), userID, c.Param("id"), c.Param("episodeId"), index, req)
		}))
	}
	r.POST("/dramas/:id/retry-failed/:scope", dramaRoute(svc, 4<<10, func(c *gin.Context, userID string) (any, error) {
		if c.GetHeader(dramaEditorContractHeader) == "1" {
			var req service.RetryFailedDramaCommandRequest
			if err := bindDramaJSON(c, &req); err != nil {
				return nil, err
			}
			if req.Scope != c.Param("scope") {
				return nil, service.BadAuthRequest("重试范围与当前路径不一致")
			}
			return svc.RetryFailedStudioDramaCommand(c.Request.Context(), platformintegration.Session(c.Request), userID, c.Param("id"), req)
		}
		return svc.RetryFailedDrama(userID, c.Param("id"), c.Param("scope"))
	}))
	if svc.UsesPlatformIdentity() {
		r.POST("/dramas/:id/jobs/:jobId/reconcile-original", dramaRoute(svc, 4<<10, func(c *gin.Context, userID string) (any, error) {
			var req struct {
				ExpectedTaskID string `json:"expectedTaskId"`
			}
			if err := bindDramaJSON(c, &req); err != nil {
				return nil, err
			}
			state, err := svc.ReconcileOriginalDramaMedia(c.Request.Context(), platformintegration.Session(c.Request), userID, c.Param("id"), c.Param("jobId"), req.ExpectedTaskID)
			c.Header("Cache-Control", "private, no-store")
			return gin.H{"state": state}, err
		}))
	}
	r.POST("/dramas/:id/jobs/:jobId/cancel", dramaRoute(svc, 4<<10, func(c *gin.Context, userID string) (any, error) {
		if c.GetHeader(dramaEditorContractHeader) == "1" {
			var req service.CancelDramaJobCommandRequest
			if err := bindDramaJSON(c, &req); err != nil {
				return nil, err
			}
			return svc.CancelStudioDramaJobCommand(c.Request.Context(), platformintegration.Session(c.Request), userID, c.Param("id"), c.Param("jobId"), req)
		}
		return svc.CancelDramaJob(userID, c.Param("id"), c.Param("jobId"))
	}))
	r.POST("/dramas/:id/episodes/:episodeId/rewrite", dramaRoute(svc, 16<<10, func(c *gin.Context, userID string) (any, error) {
		if c.GetHeader(dramaEditorContractHeader) == "1" && svc.UsesPlatformIdentity() {
			var req service.DramaEpisodeRewriteCommandRequest
			if err := bindDramaJSON(c, &req); err != nil {
				return nil, err
			}
			return svc.RewriteStudioDramaEpisodeCommand(c.Request.Context(), platformintegration.Session(c.Request), userID, c.Param("id"), c.Param("episodeId"), req)
		}
		var req service.RewriteDramaEpisodeRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.RewriteDramaEpisode(userID, c.Param("id"), c.Param("episodeId"), req)
	}))
	r.PUT("/dramas/:id/episodes/:episodeId/final", dramaRoute(svc, 4<<10, func(c *gin.Context, userID string) (any, error) {
		if c.GetHeader(dramaEditorContractHeader) == "1" {
			var req service.DramaFinalCommandRequest
			if err := bindDramaJSON(c, &req); err != nil {
				return nil, err
			}
			result, err := svc.SaveStudioDramaFinalCommand(c.Request.Context(), platformintegration.Session(c.Request), userID, c.Param("id"), c.Param("episodeId"), req)
			if err != nil {
				return nil, err
			}
			return dramaEditReceiptResponse(c, svc, userID, result)
		}
		var req service.SaveDramaFinalRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.SaveDramaFinal(userID, c.Param("id"), c.Param("episodeId"), req)
	}))
	r.PUT("/dramas/:id/episodes/:episodeId/segments/:index/current-take", dramaRoute(svc, 4<<10, func(c *gin.Context, userID string) (any, error) {
		index, err := strconv.Atoi(c.Param("index"))
		if err != nil || index < 0 {
			return nil, service.BadAuthRequest("剧情段序号无效")
		}
		if c.GetHeader(dramaEditorContractHeader) == "1" {
			var req service.DramaRestoreTakeCommandRequest
			if err := bindDramaJSON(c, &req); err != nil {
				return nil, err
			}
			return svc.RestoreStudioDramaSegmentTakeCommand(c.Request.Context(), platformintegration.Session(c.Request), userID, c.Param("id"), c.Param("episodeId"), index, req)
		}
		var req service.RestoreDramaSegmentTakeRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.RestoreDramaSegmentTake(userID, c.Param("id"), c.Param("episodeId"), index, req)
	}))
	r.POST("/dramas/:id/episodes/:episodeId/jianying-draft/preview", dramaRoute(svc, 16<<10, func(c *gin.Context, userID string) (any, error) {
		var req service.DramaJianyingDraftRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		c.Header("Cache-Control", "private, no-store")
		return svc.PreviewDramaJianyingDraft(userID, c.Param("id"), c.Param("episodeId"), req)
	}))

	r.POST("/dramas/:id/retry-failed", dramaRoute(svc, 4<<10, func(c *gin.Context, userID string) (any, error) {
		if c.GetHeader(dramaEditorContractHeader) == "1" {
			var req service.RetryFailedDramaCommandRequest
			if err := bindDramaJSON(c, &req); err != nil {
				return nil, err
			}
			if req.Scope != "all" {
				return nil, service.BadAuthRequest("重试范围与当前路径不一致")
			}
			return svc.RetryFailedStudioDramaCommand(c.Request.Context(), platformintegration.Session(c.Request), userID, c.Param("id"), req)
		}
		return svc.RetryFailedDrama(userID, c.Param("id"))
	}))
	r.POST("/dramas/:id/media/release", dramaRoute(svc, 16<<10, func(c *gin.Context, userID string) (any, error) {
		if c.GetHeader(dramaEditorContractHeader) == "1" {
			var req service.ReleaseDramaMediaCommandRequest
			if err := bindDramaJSON(c, &req); err != nil {
				return nil, err
			}
			return svc.ReleaseStudioDramaMediaCommand(c.Request.Context(), platformintegration.Session(c.Request), userID, c.Param("id"), req)
		}
		var req service.ReleaseDramaMediaRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.ReleaseDramaMedia(userID, c.Param("id"), req)
	}))
	r.POST("/dramas/:id/cast/regenerate-all", dramaRoute(svc, 16<<10, func(c *gin.Context, userID string) (any, error) {
		if c.GetHeader(dramaEditorContractHeader) == "1" {
			var req service.RegenerateDramaCastsCommandRequest
			if err := bindDramaJSON(c, &req); err != nil {
				return nil, err
			}
			return svc.RegenerateStudioDramaCastsCommand(c.Request.Context(), platformintegration.Session(c.Request), userID, c.Param("id"), req)
		}
		var req service.RegenerateDramaCastsRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.RegenerateDramaCasts(userID, c.Param("id"), req)
	}))

	r.POST("/dramas/:id/episodes/:episodeId/rescript", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return svc.RescriptDramaEpisode(userID, c.Param("id"), c.Param("episodeId"))
	}))
	r.POST("/dramas/:id/episodes/:episodeId/segments/generate", dramaRoute(svc, 16<<10, func(c *gin.Context, userID string) (any, error) {
		if c.GetHeader(dramaEditorContractHeader) == "1" && svc.UsesPlatformIdentity() {
			var req service.ExecuteDramaActionRequest
			if err := bindDramaJSON(c, &req); err != nil {
				return nil, err
			}
			if req.Operation != "segment.generate" || req.Target.EpisodeID != c.Param("episodeId") {
				return nil, service.BadAuthRequest("预检目标与当前集不一致")
			}
			return svc.ExecutePreviewedDramaAction(c.Request.Context(), platformintegration.Session(c.Request), userID, c.Param("id"), req)
		}
		var req service.GenerateDramaSegmentsRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.GenerateDramaSegments(userID, c.Param("id"), c.Param("episodeId"), req)
	}))
	r.POST("/dramas/:id/episodes/:episodeId/segments/prompts", dramaRoute(svc, 16<<10, func(c *gin.Context, userID string) (any, error) {
		if c.GetHeader(dramaEditorContractHeader) == "1" && svc.UsesPlatformIdentity() {
			var req service.DramaSegmentPromptsCommandRequest
			if err := bindDramaJSON(c, &req); err != nil {
				return nil, err
			}
			return svc.RequestStudioDramaSegmentPromptsCommand(c.Request.Context(), platformintegration.Session(c.Request), userID, c.Param("id"), c.Param("episodeId"), req)
		}
		var req service.GenerateDramaSegmentsRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.RequestDramaSegmentPrompts(userID, c.Param("id"), c.Param("episodeId"), req)
	}))
	registerDramaReprocessRoute(r, svc)

	// 把精修画布上的视频采用为本段当前视频：默认只换本段，cascade 时后续已生成的段重新排队。
	r.PUT("/dramas/:id/episodes/:episodeId/segments/:index/video", dramaRoute(svc, 64<<10, func(c *gin.Context, userID string) (any, error) {
		index, err := strconv.Atoi(c.Param("index"))
		if err != nil || index < 0 {
			return nil, service.BadAuthRequest("剧情段序号无效")
		}
		if c.GetHeader(dramaEditorContractHeader) == "1" {
			var req service.DramaAdoptVideoCommandRequest
			if err := bindDramaJSON(c, &req); err != nil {
				return nil, err
			}
			return svc.AdoptStudioDramaSegmentVideoCommand(c.Request.Context(), platformintegration.Session(c.Request), userID, c.Param("id"), c.Param("episodeId"), index, req)
		}
		var req service.AdoptDramaSegmentVideoRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.AdoptDramaSegmentVideo(userID, c.Param("id"), c.Param("episodeId"), index, req)
	}))

	// 导出剪映草稿：表单字段 draftRoot 是用户本机的剪映草稿目录，captions=1 时附带台词字幕轨。
	// 用表单 POST 而不是 GET，避免本机路径进入访问日志与浏览器历史。
	r.POST("/dramas/:id/episodes/:episodeId/jianying-draft", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
		archive, err := svc.PrepareDramaJianyingDraft(user.ID, c.Param("id"), c.Param("episodeId"), service.DramaJianyingDraftRequest{DraftRoot: c.PostForm("draftRoot"), Captions: c.PostForm("captions") == "1", Revision: c.PostForm("revision"), AllowIncomplete: c.PostForm("allowIncomplete") == "1", AllowStale: c.PostForm("allowStale") == "1"})
		if err != nil {
			failService(c, err)
			return
		}
		streamDramaArchive(c, svc, user.ID, archive)
	})
	// 打包资产：表单字段 episodeId 可重复，media=1 打包媒体文件，prompts=1 打包提示词。
	r.POST("/dramas/:id/asset-package", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
		archive, err := svc.PrepareDramaAssetPackage(user.ID, c.Param("id"), service.DramaAssetPackageRequest{EpisodeIDs: c.PostFormArray("episodeId"), Media: c.PostForm("media") == "1", Prompts: c.PostForm("prompts") == "1"})
		if err != nil {
			failService(c, err)
			return
		}
		streamDramaArchive(c, svc, user.ID, archive)
	})

	r.PUT("/dramas/:id/cast/:castId/image", dramaRoute(svc, 4<<10, func(c *gin.Context, userID string) (any, error) {
		if c.GetHeader(dramaEditorContractHeader) == "1" {
			var req service.DramaCastImageCommandRequest
			if err := bindDramaJSON(c, &req); err != nil {
				return nil, err
			}
			result, err := svc.SetStudioDramaCastImageCommand(c.Request.Context(), platformintegration.Session(c.Request), userID, c.Param("id"), c.Param("castId"), req)
			if err != nil {
				return nil, err
			}
			return dramaEditReceiptResponse(c, svc, userID, result)
		}
		var req service.SetDramaCastImageRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.SetDramaCastImage(userID, c.Param("id"), c.Param("castId"), req)
	}))

	r.PUT("/dramas/:id/cast/:castId/voice", dramaRoute(svc, 4<<10, func(c *gin.Context, userID string) (any, error) {
		if c.GetHeader(dramaEditorContractHeader) == "1" {
			var req service.DramaCastVoiceCommandRequest
			if err := bindDramaJSON(c, &req); err != nil {
				return nil, err
			}
			result, err := svc.SetStudioDramaCastVoiceCommand(c.Request.Context(), platformintegration.Session(c.Request), userID, c.Param("id"), c.Param("castId"), req, false)
			if err != nil {
				return nil, err
			}
			return dramaEditReceiptResponse(c, svc, userID, result)
		}
		var req service.SetDramaCastVoiceRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.SetDramaCastVoice(userID, c.Param("id"), c.Param("castId"), req, false)
	}))
	r.DELETE("/dramas/:id/cast/:castId/voice", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		baseline, err := dramaDeleteBaseline(c)
		if err != nil {
			return nil, err
		}
		req := service.SetDramaCastVoiceRequest{RestyleSegments: c.Query("restyleSegments") == "true", ExpectedRevision: baseline.ExpectedRevision}
		if c.GetHeader(dramaEditorContractHeader) == "1" {
			result, err := svc.SetStudioDramaCastVoiceCommand(c.Request.Context(), platformintegration.Session(c.Request), userID, c.Param("id"), c.Param("castId"), service.DramaCastVoiceCommandRequest{SetDramaCastVoiceRequest: req, CommandID: c.Query("commandId")}, true)
			if err != nil {
				return nil, err
			}
			return dramaEditReceiptResponse(c, svc, userID, result)
		}
		return svc.SetDramaCastVoice(userID, c.Param("id"), c.Param("castId"), req, true)
	}))
	r.POST("/dramas/:id/cast/:castId/regenerate", dramaRoute(svc, 16<<10, func(c *gin.Context, userID string) (any, error) {
		if c.GetHeader(dramaEditorContractHeader) == "1" && svc.UsesPlatformIdentity() {
			var req service.ExecuteDramaActionRequest
			if err := bindDramaJSON(c, &req); err != nil {
				return nil, err
			}
			if req.Operation != "cast.regenerate" || req.Target.CastID != c.Param("castId") {
				return nil, service.BadAuthRequest("预检目标与当前资产不一致")
			}
			return svc.ExecutePreviewedDramaAction(c.Request.Context(), platformintegration.Session(c.Request), userID, c.Param("id"), req)
		}
		var req struct {
			RestyleSegments bool   `json:"restyleSegments"`
			DispatchPolicy  string `json:"dispatchPolicy,omitempty"`
		}
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.RegenerateDramaCast(userID, c.Param("id"), c.Param("castId"), req.RestyleSegments, req.DispatchPolicy)
	}))
}

func registerDramaProductionReads(r *gin.RouterGroup, svc *service.Service) {
	r.GET("/dramas/:id/live-content", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return svc.DramaLiveContent(userID, c.Param("id"))
	}))
	r.GET("/dramas/:id/jobs", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		limit, err := parsePositiveQueryInt(c.Query("limit"), 60)
		if err != nil {
			return nil, service.BadAuthRequest("数量无效")
		}
		return svc.DramaJobs(userID, c.Param("id"), limit, c.Query("cursor"), c.Query("status"), c.Query("episodeId"))
	}))
	r.GET("/dramas/:id/jobs/:jobId", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return svc.DramaJobDetail(userID, c.Param("id"), c.Param("jobId"))
	}))
	r.GET("/dramas/:id/chapters", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		chapters, err := svc.DramaChapterOutline(userID, c.Param("id"))
		return gin.H{"chapters": chapters}, err
	}))
	r.GET("/dramas/:id/chapters/:chapterId", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		chapter, err := svc.DramaChapter(userID, c.Param("id"), c.Param("chapterId"))
		return gin.H{"chapter": chapter}, err
	}))
	r.GET("/dramas/:id/episodes/:episodeId", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return svc.DramaEpisodeDetail(userID, c.Param("id"), c.Param("episodeId"))
	}))
	r.GET("/dramas/:id/canvas", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return svc.DramaCanvas(userID, c.Param("id"))
	}))
	r.GET("/dramas/:id/takes", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return svc.DramaTakes(userID, c.Param("id"), c.Query("ownerId"), c.Query("kind"))
	}))
	r.GET("/dramas/:id/cast", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		casts, err := svc.DramaCasts(userID, c.Param("id"))
		return gin.H{"cast": casts}, err
	}))
	r.GET("/dramas/:id/cast/:castId/impact", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		limit, err := parsePositiveQueryInt(c.Query("limit"), 50)
		if err != nil || limit > 100 {
			return nil, service.BadAuthRequest("影响清单分页参数无效")
		}
		return svc.DramaCastImpact(userID, c.Param("id"), c.Param("castId"), service.DramaCastImpactRequest{Limit: limit, Cursor: c.Query("cursor")})
	}))
}

func registerDramaReprocessRoute(r *gin.RouterGroup, svc *service.Service) {
	r.POST("/dramas/:id/episodes/:episodeId/segments/:index/reprocess", dramaRoute(svc, 4<<10, func(c *gin.Context, userID string) (any, error) {
		index, err := strconv.Atoi(c.Param("index"))
		if err != nil || index < 0 {
			return nil, service.BadAuthRequest("剧情段序号无效")
		}
		if c.GetHeader(dramaEditorContractHeader) == "1" {
			var req service.ReprocessDramaSegmentVideoCommandRequest
			if err := bindDramaJSON(c, &req); err != nil {
				return nil, err
			}
			return svc.ReprocessStudioDramaSegmentVideoCommand(c.Request.Context(), platformintegration.Session(c.Request), userID, c.Param("id"), c.Param("episodeId"), index, req)
		}
		return svc.ReprocessDramaSegmentVideo(userID, c.Param("id"), c.Param("episodeId"), index)
	}))
}

func registerDramaModeRoute(r gin.IRouter, svc *service.Service) {
	r.POST("/dramas/:id/mode", dramaRoute(svc, 16<<10, func(c *gin.Context, userID string) (any, error) {
		var req service.SetDramaModeCommandRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.SetStudioDramaModeCommand(c.Request.Context(), platformintegration.Session(c.Request), userID, c.Param("id"), req)
	}))
}
