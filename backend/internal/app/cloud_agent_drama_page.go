package app

import (
	"encoding/json"
	"reflect"
	"strings"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// Layout tools can arrange bound nodes, but business text/media must use the
// same revisioned Drama commands even when no editor is open to synchronize it.
func validateAgentDramaCanvasMutation(before, after map[string]any) error {
	current := map[string]map[string]any{}
	for _, node := range creationMaps(after["nodes"]) {
		current[stringValue(node["id"])] = node
	}
	for _, node := range creationMaps(before["nodes"]) {
		meta, _ := node["metadata"].(map[string]any)
		binding, ok := meta["dramaBinding"].(map[string]any)
		if !ok {
			continue
		}
		next := current[stringValue(node["id"])]
		nextMeta, _ := next["metadata"].(map[string]any)
		fields := []string{"content"}
		if stringValue(binding["field"]) == "shots" {
			fields = []string{"storyboard"}
		}
		if strings.HasSuffix(stringValue(binding["field"]), "ResourceId") {
			fields = []string{"storageKey", "prompt", "composerContent"}
		}
		if next == nil || !reflect.DeepEqual(binding, nextMeta["dramaBinding"]) {
			return BadAuthRequest("作品绑定内容请使用 drama_edit；布局操作不删除或解除作品对象")
		}
		for _, field := range fields {
			if !reflect.DeepEqual(meta[field], nextMeta[field]) {
				return BadAuthRequest("请用 drama_get_context 读取对象版本，再用 drama_edit 修改作品；制作使用 drama_produce")
			}
		}
	}
	return nil
}

// Only identities cross the UI boundary. Content and revisions are read under
// the authenticated owner; the persisted request freezes this round's target.
type AgentPageContext struct {
	Kind      string `json:"kind"`
	ProjectID string `json:"projectId,omitempty"`
	View      string `json:"view,omitempty"`
	EpisodeID string `json:"episodeId,omitempty"`
	ShotID    string `json:"shotId,omitempty"`
	SegmentID string `json:"segmentId,omitempty"`
	CastID    string `json:"castId,omitempty"`
}

func agentPageContextKey(page *AgentPageContext) string {
	if page == nil {
		return ""
	}
	raw, _ := json.Marshal(page)
	return string(raw)
}

func validateAgentPageContext(page *AgentPageContext) error {
	if page == nil {
		return nil
	}
	if page.Kind != "drama" || page.ProjectID == "" {
		return BadAuthRequest("无效的作品上下文")
	}
	for _, id := range []string{page.ProjectID, page.EpisodeID, page.ShotID, page.SegmentID, page.CastID} {
		if len(id) > 80 || strings.ContainsAny(id, " \t\r\n\x00/\\") {
			return BadAuthRequest("无效的作品对象标识")
		}
	}
	if (page.ShotID != "" || page.SegmentID != "") && page.EpisodeID == "" {
		return BadAuthRequest("镜头与片段必须绑定所属集")
	}
	return nil
}

func (s *Service) validateAgentDramaPage(owner string, page *AgentPageContext, canvas *model.CanvasProject) error {
	if err := validateAgentPageContext(page); err != nil || page == nil {
		return err
	}
	if _, _, err := s.dramaForUser(owner, page.ProjectID); err != nil {
		return err
	}
	if canvas != nil && canvas.ProjectID != page.ProjectID {
		return BadAuthRequest("画布与当前作品不一致")
	}
	if page.EpisodeID != "" {
		if _, err := s.repo.DramaEpisode(page.ProjectID, page.EpisodeID); err != nil {
			return dramaLookupError(err)
		}
	}
	if page.CastID != "" {
		if _, err := s.repo.DramaCast(page.ProjectID, page.CastID); err != nil {
			return dramaLookupError(err)
		}
	}
	if page.ShotID != "" {
		shot, err := s.repo.DramaShot(page.ProjectID, page.ShotID)
		if err != nil {
			return dramaLookupError(err)
		}
		if shot.EpisodeID != page.EpisodeID {
			return BadAuthRequest("镜头不属于当前集")
		}
	}
	if page.SegmentID != "" {
		segment, err := s.repo.DramaSegment(page.ProjectID, page.SegmentID)
		if err != nil {
			return dramaLookupError(err)
		}
		if segment.EpisodeID != page.EpisodeID {
			return BadAuthRequest("片段不属于当前集")
		}
	}
	return nil
}

func cloudAgentDramaTarget(repo *repository.Repository, owner string, req CloudAgentRequest) (string, map[string]map[string]any, error) {
	if req.PageContext != nil {
		if req.CanvasID == "" {
			return req.PageContext.ProjectID, map[string]map[string]any{}, nil
		}
		canvas, nodes, err := cloudAgentDramaCanvas(repo, owner, req.CanvasID)
		if err != nil {
			return "", nil, err
		}
		if canvas.ProjectID != req.PageContext.ProjectID {
			return "", nil, BadAuthRequest("作品目标已变化")
		}
		return canvas.ProjectID, nodes, nil
	}
	canvas, nodes, err := cloudAgentDramaCanvas(repo, owner, req.CanvasID)
	if err != nil {
		return "", nil, err
	}
	return canvas.ProjectID, nodes, nil
}
