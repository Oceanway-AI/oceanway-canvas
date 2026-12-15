package handler

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"yingce/backend/internal/service"
)

const dramaEditorContractHeader = "X-Studio-Drama-Contract"

// Partial rollout is explicit: v1 is accepted only on actions with durable receipts.
func validateDramaEditorContract(c *gin.Context) error {
	version := c.GetHeader(dramaEditorContractHeader)
	if version == "" {
		return nil
	}
	if version != "1" {
		err := service.NewAppError(http.StatusConflict, "短剧编辑合同版本不支持，请刷新页面")
		err.Reason = "drama_contract_version_unsupported"
		return err
	}
	if c.Request.Method == http.MethodGet {
		return nil
	}
	path := c.FullPath()
	if c.Request.Method == http.MethodPost && strings.HasSuffix(path, "/dramas/:id/episodes/:episodeId/first-shot") {
		return nil
	}
	if c.Request.Method == http.MethodPost && strings.HasSuffix(path, "/dramas/:id/episodes/:episodeId/segments/:index/reprocess") {
		return nil
	}
	if c.Request.Method == http.MethodPost && strings.HasSuffix(path, "/dramas/:id/cast/regenerate-all") {
		return nil
	}
	if c.Request.Method == http.MethodPut && (strings.HasSuffix(path, "/dramas/:id/episodes/:episodeId/segments/:index/current-take") || strings.HasSuffix(path, "/dramas/:id/episodes/:episodeId/segments/:index/video")) {
		return nil
	}
	if c.Request.Method == http.MethodDelete && strings.HasSuffix(path, "/dramas/:id") {
		return nil
	}
	if c.Request.Method == http.MethodPost && (strings.HasSuffix(path, "/dramas/:id/cast/import") || strings.HasSuffix(path, "/dramas/:id/jobs/:jobId/cancel") || strings.HasSuffix(path, "/dramas/:id/regenerate-truncated-bible")) {
		return nil
	}
	if c.Request.Method == http.MethodPut && strings.HasSuffix(path, "/dramas/:id/episodes/:episodeId/final") {
		return nil
	}
	if c.Request.Method == http.MethodPost && (strings.HasSuffix(path, "/dramas/:id/retry-failed") || strings.HasSuffix(path, "/dramas/:id/retry-failed/:scope")) {
		return nil
	}
	if c.Request.Method == http.MethodPost && (strings.HasSuffix(path, "/dramas/:id/mode") || strings.HasSuffix(path, "/dramas/:id/media/release") || strings.HasSuffix(path, "/dramas/:id/episodes/:episodeId/approve") || strings.HasSuffix(path, "/dramas/:id/shots/:shotId/insert")) || c.Request.Method == http.MethodDelete && (strings.HasSuffix(path, "/dramas/:id/shots/:shotId") || strings.HasSuffix(path, "/dramas/:id/looks/:lookId")) {
		return nil
	}
	if c.Request.Method == http.MethodPost && (strings.HasSuffix(path, "/dramas/:id/episodes") || strings.HasSuffix(path, "/dramas/:id/chapters/produce")) || c.Request.Method == http.MethodDelete && strings.HasSuffix(path, "/dramas/:id/episodes/:episodeId") {
		return nil
	}
	if c.Request.Method == http.MethodPatch && (strings.HasSuffix(path, "/dramas/:id/settings") || strings.HasSuffix(path, "/dramas/:id/cast/:castId") || strings.HasSuffix(path, "/dramas/:id/looks/:lookId")) {
		return nil
	}
	if c.Request.Method == http.MethodPut && (strings.HasSuffix(path, "/dramas/:id/cast/:castId/image") || strings.HasSuffix(path, "/dramas/:id/cast/:castId/voice")) || c.Request.Method == http.MethodDelete && strings.HasSuffix(path, "/dramas/:id/cast/:castId/voice") || c.Request.Method == http.MethodPost && strings.HasSuffix(path, "/dramas/:id/cast/:castId/looks") {
		return nil
	}
	if c.Request.Method == http.MethodPatch && (strings.HasSuffix(path, "/dramas/:id/episodes/:episodeId/segments/:index") || strings.HasSuffix(path, "/dramas/:id/shots/:shotId") || strings.HasSuffix(path, "/dramas/:id/chapters/:chapterId") || strings.HasSuffix(path, "/dramas/:id/episodes/:episodeId")) {
		return nil
	}
	if c.Request.Method == http.MethodPost && (strings.HasSuffix(path, "/dramas/:id/actions/preview") || strings.HasSuffix(path, "/dramas/:id/remaining-estimate") || strings.HasSuffix(path, "/dramas/:id/cast/:castId/regenerate") || strings.HasSuffix(path, "/dramas/:id/episodes/:episodeId/segments/generate")) {
		return nil
	}
	if c.Request.Method == http.MethodPost && (strings.HasSuffix(path, "/dramas/:id/episodes/:episodeId/segments/prompts") || strings.HasSuffix(path, "/dramas/:id/episodes/:episodeId/rewrite")) {
		return nil
	}
	if c.Request.Method == http.MethodPost && (strings.HasSuffix(path, "/dramas") || strings.HasSuffix(path, "/dramas/:id/cast") || strings.HasSuffix(path, "/segments/:index/prompt-rewrite")) || c.Request.Method == http.MethodPut && strings.HasSuffix(path, "/dramas/:id/draft") {
		return nil
	}
	err := service.NewAppError(http.StatusNotImplemented, "此操作的命令恢复合同尚未开放，请保留输入")
	err.Reason = "drama_contract_operation_unavailable"
	return err
}

func dramaEditReceiptResponse(c *gin.Context, svc *service.Service, owner string, receipt service.DramaEditCommandAccepted) (any, error) {
	result := gin.H{"saved": true, "receipt": receipt, "command": receipt.Command, "supersededSinceApply": false}
	// A current projection is not the committed result. Its failure must not turn
	// an applied command back into an unknown write or encourage a new command.
	unavailable := func() (any, error) {
		result["currentUnavailable"] = true
		return result, nil
	}
	projectID := c.Param("id")
	if receipt.ObjectType == "production" {
		summary, err := svc.DramaSummary(owner, projectID)
		if err != nil {
			return unavailable()
		}
		result["summary"], result["supersededSinceApply"] = summary, summary.Production.Revision != receipt.Revision
		return result, nil
	}
	if receipt.ObjectType == "cast" {
		casts, err := svc.DramaCasts(owner, projectID)
		if err != nil {
			return unavailable()
		}
		result["supersededSinceApply"] = true
		for _, cast := range casts {
			if cast.ID == receipt.ObjectID {
				result["cast"], result["supersededSinceApply"] = cast, cast.Revision != receipt.Revision
			}
		}
		if receipt.ParentID != "" {
			for _, cast := range casts {
				if cast.ID == receipt.ParentID {
					result["parent"] = cast
					if cast.Revision != receipt.ParentRevision {
						result["supersededSinceApply"] = true
					}
				}
			}
		}
		return result, nil
	}
	if receipt.ObjectType == "chapter" {
		chapter, err := svc.DramaChapter(owner, projectID, receipt.ObjectID)
		if err != nil {
			return unavailable()
		}
		result["chapter"], result["supersededSinceApply"] = chapter, chapter.Revision != receipt.Revision
		return result, nil
	}
	detail, err := svc.DramaEpisodeDetail(owner, projectID, receipt.EpisodeID)
	if err != nil {
		return unavailable()
	}
	result["episodeRevision"] = detail.Episode.Revision
	result["supersededSinceApply"] = detail.Episode.Revision != receipt.EpisodeRevision
	if receipt.ObjectType == "episode" {
		result["episode"] = detail.Episode
		return result, nil
	}
	for _, segment := range detail.Segments {
		if segment.ID != receipt.SegmentID {
			continue
		}
		result["segment"], result["segmentId"], result["segmentRevision"] = segment, segment.ID, segment.Revision
		result["supersededSinceApply"] = detail.Episode.Revision != receipt.EpisodeRevision || segment.Revision != receipt.SegmentRevision
		if receipt.ObjectType == "shot" {
			for _, shot := range detail.Shots {
				if shot.ID == receipt.ObjectID {
					result["shot"] = shot
					return result, nil
				}
			}
			result["supersededSinceApply"] = true
		}
		return result, nil
	}
	result["supersededSinceApply"] = true
	return result, nil
}

func dramaDeleteBaseline(c *gin.Context) (service.DramaDeleteEditRequest, error) {
	var result service.DramaDeleteEditRequest
	for key, value := range map[string]**int64{
		"expectedRevision": &result.ExpectedRevision, "expectedProductionRevision": &result.ExpectedProductionRevision,
		"expectedEpisodeRevision": &result.ExpectedEpisodeRevision, "expectedSegmentRevision": &result.ExpectedSegmentRevision,
	} {
		raw, exists := c.GetQuery(key)
		if !exists {
			continue
		}
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n < 0 {
			return result, service.BadAuthRequest("编辑版本无效")
		}
		*value = &n
	}
	result.ExpectedSegmentID = c.Query("expectedSegmentId")
	return result, nil
}

func dramaOptionalRevisionQuery(c *gin.Context, key string) (*int64, error) {
	raw, exists := c.GetQuery(key)
	if !exists {
		return nil, nil
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n < 0 {
		return nil, service.BadAuthRequest("编辑版本无效")
	}
	return &n, nil
}

func dramaV1CommandRequired(commandID string, expectedRevision *int64, requireRevision bool) error {
	if strings.TrimSpace(commandID) != "" && (!requireRevision || expectedRevision != nil && *expectedRevision >= 0) {
		return nil
	}
	err := service.NewAppError(http.StatusPreconditionRequired, "需要操作编号和编辑时读取的版本")
	err.Reason = "drama_precondition_required"
	return err
}
