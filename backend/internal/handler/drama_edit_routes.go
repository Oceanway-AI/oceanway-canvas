package handler

import (
	"net/http"
	"strconv"

	"yingce/backend/internal/platformintegration"
	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

// registerDramaEditRoutes exposes existing content and cast editing independently
// of paid generation. Execution and budget checks stay on their original paths.
func registerDramaEditRoutes(r *gin.RouterGroup, svc *service.Service) {
	if svc.UsesPlatformIdentity() {
		r.POST("/dramas/:id/actions/preview", dramaRoute(svc, 64<<10, func(c *gin.Context, userID string) (any, error) {
			var req service.DramaActionPreviewRequest
			if err := bindDramaJSON(c, &req); err != nil {
				return nil, err
			}
			c.Header("Cache-Control", "private, no-store")
			if !svc.StudioNativePaidEnabled() {
				switch req.Operation {
				case "segment.edit", "shot.edit", "chapter.edit", "cast.edit", "settings.edit":
				default:
					return nil, service.NewAppError(http.StatusNotImplemented, "此制作操作暂不可用")
				}
			}
			return svc.PreviewStudioDramaAction(c.Request.Context(), platformintegration.Session(c.Request), userID, c.Param("id"), req)
		}))
	}

	r.POST("/dramas/:id/cast", dramaRoute(svc, 128<<10, func(c *gin.Context, userID string) (any, error) {
		var req service.CreateDramaCastCommandRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		if c.GetHeader(dramaEditorContractHeader) == "1" && svc.UsesPlatformIdentity() {
			if err := dramaV1CommandRequired(req.CommandID, nil, false); err != nil {
				return nil, err
			}
			result, err := svc.CreateStudioDramaCastCommand(c.Request.Context(), platformintegration.Session(c.Request), userID, c.Param("id"), req)
			return result, err
		}
		cast, err := svc.CreateDramaCast(userID, c.Param("id"), req.CreateDramaCastRequest)
		return gin.H{"cast": cast}, err
	}))

	r.POST("/dramas/:id/cast/import", dramaRoute(svc, 64<<10, func(c *gin.Context, userID string) (any, error) {
		if c.GetHeader(dramaEditorContractHeader) == "1" {
			var req service.ImportDramaCastCommandRequest
			if err := bindDramaJSON(c, &req); err != nil {
				return nil, err
			}
			return svc.ImportStudioDramaCastCommand(c.Request.Context(), platformintegration.Session(c.Request), userID, c.Param("id"), req)
		}
		var req service.ImportDramaCastRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.ImportDramaCast(userID, c.Param("id"), req)
	}))

	r.POST("/dramas/:id/cast/:castId/image-prompt", dramaRoute(svc, 64<<10, func(c *gin.Context, userID string) (any, error) {
		var req service.DramaCastImagePromptRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		prompt, err := svc.PreviewDramaCastImagePrompt(userID, c.Param("id"), c.Param("castId"), req)
		return gin.H{"imagePrompt": prompt}, err
	}))

	r.PATCH("/dramas/:id/settings", dramaRoute(svc, 64<<10, func(c *gin.Context, userID string) (any, error) {
		if c.GetHeader(dramaEditorContractHeader) == "1" {
			var req service.DramaSettingsEditCommandRequest
			if err := bindDramaJSON(c, &req); err != nil {
				return nil, err
			}
			result, err := svc.UpdateStudioDramaSettingsCommand(c.Request.Context(), platformintegration.Session(c.Request), userID, c.Param("id"), req)
			if err != nil {
				return nil, err
			}
			return dramaEditReceiptResponse(c, svc, userID, result)
		}
		var req service.UpdateDramaSettingsRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.UpdateDramaSettings(userID, c.Param("id"), req)
	}))

	// 章节 ID 列表上限 3000 个，每个 36 字符加 JSON 引号与逗号。
	r.POST("/dramas/:id/chapters/produce", dramaRoute(svc, 256<<10, func(c *gin.Context, userID string) (any, error) {
		if c.GetHeader(dramaEditorContractHeader) == "1" {
			var req service.DramaProduceChaptersCommandRequest
			if err := bindDramaJSON(c, &req); err != nil {
				return nil, err
			}
			return svc.ProduceStudioDramaChaptersCommand(c.Request.Context(), platformintegration.Session(c.Request), userID, c.Param("id"), req)
		}
		var req service.ProduceDramaChaptersRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.ProduceDramaChapters(userID, c.Param("id"), req)
	}))

	r.PATCH("/dramas/:id/chapters/:chapterId", dramaRoute(svc, 1<<20, func(c *gin.Context, userID string) (any, error) {
		if c.GetHeader(dramaEditorContractHeader) == "1" && svc.UsesPlatformIdentity() {
			var req service.DramaChapterEditCommandRequest
			if err := bindDramaJSON(c, &req); err != nil {
				return nil, err
			}
			result, err := svc.UpdateStudioDramaChapterCommand(c.Request.Context(), platformintegration.Session(c.Request), userID, c.Param("id"), c.Param("chapterId"), req)
			if err != nil {
				return nil, err
			}
			return dramaEditReceiptResponse(c, svc, userID, result)
		}
		var req service.UpdateDramaChapterRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		chapter, err := svc.UpdateDramaChapter(userID, c.Param("id"), c.Param("chapterId"), req)
		return gin.H{"chapter": chapter}, err
	}))

	// 逐集追加或插到某一集前后：单集原文上限 1.2 万字，UTF-8 加 JSON 转义留足余量。
	r.POST("/dramas/:id/episodes", dramaRoute(svc, 1<<20, func(c *gin.Context, userID string) (any, error) {
		if c.GetHeader(dramaEditorContractHeader) == "1" {
			var req service.DramaAddEpisodeCommandRequest
			if err := bindDramaJSON(c, &req); err != nil {
				return nil, err
			}
			return svc.AddStudioDramaEpisodeCommand(c.Request.Context(), platformintegration.Session(c.Request), userID, c.Param("id"), req)
		}
		var req service.AddDramaEpisodeRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.AddDramaEpisode(userID, c.Param("id"), req)
	}))

	// confirm 是用户输入的确认文字；本集生成过视频时必须是“第 N 集”。
	r.DELETE("/dramas/:id/episodes/:episodeId", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		baseline, err := dramaDeleteBaseline(c)
		if err != nil {
			return nil, err
		}
		if c.GetHeader(dramaEditorContractHeader) == "1" {
			return svc.DeleteStudioDramaEpisodeCommand(c.Request.Context(), platformintegration.Session(c.Request), userID, c.Param("id"), c.Param("episodeId"), service.DramaDeleteEpisodeCommandRequest{DramaDeleteEditRequest: baseline, CommandID: c.Query("commandId"), Confirm: c.Query("confirm")})
		}
		return gin.H{"deleted": true}, svc.DeleteDramaEpisode(userID, c.Param("id"), c.Param("episodeId"), c.Query("confirm"), baseline)
	}))

	r.PATCH("/dramas/:id/episodes/:episodeId", dramaRoute(svc, 16<<10, func(c *gin.Context, userID string) (any, error) {
		if c.GetHeader(dramaEditorContractHeader) == "1" && svc.UsesPlatformIdentity() {
			var req service.DramaEpisodeEditCommandRequest
			if err := bindDramaJSON(c, &req); err != nil {
				return nil, err
			}
			result, err := svc.UpdateStudioDramaEpisodeCommand(c.Request.Context(), platformintegration.Session(c.Request), userID, c.Param("id"), c.Param("episodeId"), req)
			if err != nil {
				return nil, err
			}
			return dramaEditReceiptResponse(c, svc, userID, result)
		}
		var req service.UpdateDramaEpisodeRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		episode, err := svc.UpdateDramaEpisode(userID, c.Param("id"), c.Param("episodeId"), req)
		return gin.H{"episode": episode}, err
	}))

	r.PATCH("/dramas/:id/episodes/:episodeId/segments/:index", dramaRoute(svc, 64<<10, func(c *gin.Context, userID string) (any, error) {
		index, err := strconv.Atoi(c.Param("index"))
		if err != nil || index < 0 {
			return nil, service.BadAuthRequest("剧情段序号无效")
		}
		if c.GetHeader(dramaEditorContractHeader) == "1" && svc.UsesPlatformIdentity() {
			var req service.DramaSegmentEditCommandRequest
			if err := bindDramaJSON(c, &req); err != nil {
				return nil, err
			}
			result, err := svc.UpdateStudioDramaSegmentCommand(c.Request.Context(), platformintegration.Session(c.Request), userID, c.Param("id"), c.Param("episodeId"), index, req)
			if err != nil {
				return nil, err
			}
			return dramaEditReceiptResponse(c, svc, userID, result)
		}
		var req service.UpdateDramaSegmentRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		if err := svc.UpdateDramaSegment(userID, c.Param("id"), c.Param("episodeId"), index, req); err != nil {
			return nil, err
		}
		detail, err := svc.DramaEpisodeDetail(userID, c.Param("id"), c.Param("episodeId"))
		if err != nil {
			return nil, err
		}
		for _, segment := range detail.Segments {
			if segment.Index == index {
				return gin.H{"saved": true, "segment": segment, "episodeRevision": detail.Episode.Revision}, nil
			}
		}
		return nil, service.NewAppError(409, "剧情段已重新拆分，请重新读取")
	}))

	// 作品的精修画布：返回最近使用的关联画布，没有时由前端新建。
	// 为投送到画布的短剧媒体登记素材记录（只建入口，不复制媒体）。
	r.POST("/dramas/:id/canvas-assets", dramaRoute(svc, 32<<10, func(c *gin.Context, userID string) (any, error) {
		var req service.DramaCanvasAssetsRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.DramaCanvasAssets(userID, c.Param("id"), req)
	}))

	// 产物版本：kind=cast|video|final，ownerId 为设定、剧情段或集 ID。
	r.PATCH("/dramas/:id/shots/:shotId", dramaRoute(svc, 64<<10, func(c *gin.Context, userID string) (any, error) {
		if c.GetHeader(dramaEditorContractHeader) == "1" && svc.UsesPlatformIdentity() {
			var req service.DramaShotEditCommandRequest
			if err := bindDramaJSON(c, &req); err != nil {
				return nil, err
			}
			result, err := svc.UpdateStudioDramaShotCommand(c.Request.Context(), platformintegration.Session(c.Request), userID, c.Param("id"), c.Param("shotId"), req)
			if err != nil {
				return nil, err
			}
			return dramaEditReceiptResponse(c, svc, userID, result)
		}
		var req service.UpdateDramaShotRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		shot, err := svc.UpdateDramaShot(userID, c.Param("id"), c.Param("shotId"), req)
		if err != nil {
			return nil, err
		}
		detail, err := svc.DramaEpisodeDetail(userID, c.Param("id"), shot.EpisodeID)
		if err != nil {
			return nil, err
		}
		result := gin.H{"shot": shot, "episodeRevision": detail.Episode.Revision}
		for _, segment := range detail.Segments {
			if segment.Index == shot.SegmentIndex {
				result["segmentRevision"], result["segmentId"] = segment.Revision, segment.ID
				break
			}
		}
		return result, nil
	}))

	r.DELETE("/dramas/:id/shots/:shotId", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		baseline, err := dramaDeleteBaseline(c)
		if err != nil {
			return nil, err
		}
		if c.GetHeader(dramaEditorContractHeader) == "1" {
			return svc.DeleteStudioDramaShotCommand(c.Request.Context(), platformintegration.Session(c.Request), userID, c.Param("id"), c.Param("shotId"), service.DramaDeleteShotCommandRequest{DramaDeleteEditRequest: baseline, CommandID: c.Query("commandId")})
		}
		return gin.H{"deleted": true}, svc.DeleteDramaShot(userID, c.Param("id"), c.Param("shotId"), baseline)
	}))

	r.PATCH("/dramas/:id/cast/:castId", dramaRoute(svc, 64<<10, func(c *gin.Context, userID string) (any, error) {
		if c.GetHeader(dramaEditorContractHeader) == "1" {
			var req service.DramaCastEditCommandRequest
			if err := bindDramaJSON(c, &req); err != nil {
				return nil, err
			}
			result, err := svc.UpdateStudioDramaCastCommand(c.Request.Context(), platformintegration.Session(c.Request), userID, c.Param("id"), c.Param("castId"), req)
			if err != nil {
				return nil, err
			}
			return dramaEditReceiptResponse(c, svc, userID, result)
		}
		var req service.UpdateDramaCastRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		cast, err := svc.UpdateDramaCast(userID, c.Param("id"), c.Param("castId"), req)
		return gin.H{"cast": cast}, err
	}))

	r.POST("/dramas/:id/cast/:castId/looks", dramaRoute(svc, 16<<10, func(c *gin.Context, userID string) (any, error) {
		if c.GetHeader(dramaEditorContractHeader) == "1" {
			var req service.DramaCastLookCommandRequest
			if err := bindDramaJSON(c, &req); err != nil {
				return nil, err
			}
			result, err := svc.AddStudioDramaCastLookCommand(c.Request.Context(), platformintegration.Session(c.Request), userID, c.Param("id"), c.Param("castId"), req)
			if err != nil {
				return nil, err
			}
			return dramaEditReceiptResponse(c, svc, userID, result)
		}
		var req service.DramaCastLookRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.AddDramaCastLook(userID, c.Param("id"), c.Param("castId"), req)
	}))

	r.PATCH("/dramas/:id/looks/:lookId", dramaRoute(svc, 16<<10, func(c *gin.Context, userID string) (any, error) {
		if c.GetHeader(dramaEditorContractHeader) == "1" {
			var req service.DramaCastLookCommandRequest
			if err := bindDramaJSON(c, &req); err != nil {
				return nil, err
			}
			result, err := svc.UpdateStudioDramaCastLookCommand(c.Request.Context(), platformintegration.Session(c.Request), userID, c.Param("id"), c.Param("lookId"), req)
			if err != nil {
				return nil, err
			}
			return dramaEditReceiptResponse(c, svc, userID, result)
		}
		var req service.DramaCastLookRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.UpdateDramaCastLook(userID, c.Param("id"), c.Param("lookId"), req)
	}))

	r.DELETE("/dramas/:id/looks/:lookId", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		baseline, err := dramaDeleteBaseline(c)
		if err != nil {
			return nil, err
		}
		if c.GetHeader(dramaEditorContractHeader) == "1" {
			parent, err := dramaOptionalRevisionQuery(c, "parentRevision")
			if err != nil {
				return nil, err
			}
			return svc.DeleteStudioDramaCastLookCommand(c.Request.Context(), platformintegration.Session(c.Request), userID, c.Param("id"), c.Param("lookId"), service.DramaDeleteLookCommandRequest{DramaDeleteEditRequest: baseline, CommandID: c.Query("commandId"), ParentRevision: parent, RestyleSegments: c.Query("restyleSegments") == "true"})
		}
		return svc.DeleteDramaCastLook(userID, c.Param("id"), c.Param("lookId"), c.Query("restyleSegments") == "true", baseline)
	}))
}
