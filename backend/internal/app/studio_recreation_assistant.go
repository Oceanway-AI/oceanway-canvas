package app

import (
	"os"
	"strings"

	"yingce/backend/internal/repository"
)

type recreationProposal struct {
	VideoNode  string   `json:"videoNodeId" description:"当前画布的参考视频节点 ID"`
	ImageNodes []string `json:"imageNodeIds" description:"有序人物或物体图片节点 ID，主参考在前" minItems:"1"`
	Prompt     string   `json:"prompt" description:"用户原意，明确需要改变和保留的内容"`
	Mode       string   `json:"mode" enum:"motion_transfer,object_swap"`
	Video      string   `json:"videoModel,omitempty" description:"用户明确选择的 Seedance 2.0 或 Mini 渠道，如 seedance-2.0-mini-ch04。不指定则使用复刻默认型号"`
	Image      string   `json:"imageModel,omitempty" description:"用户指定的图片编辑模型目录 ID。Image 2.6 对应 gpt-image-2.6-flare"`
}

func recreationImageModel(name string) string {
	name = strings.TrimSpace(name)
	switch strings.ToLower(strings.ReplaceAll(name, " ", "")) {
	case "", "image2.6", "gpt-image-2.6", "gptimage2.6", "gpt-image-2.6-flare":
		return "gpt-image-2.6-flare"
	default:
		return name
	}
}

// The tool prepares an immutable, non-billable proposal. The Studio client
// submits it under the current user's session only after a deliberate click.
func cloudAgentPrepareRecreation(repo *repository.Repository, user string, state *cloudAgentRuntime, call cloudAgentCall, _ ...*Service) (any, error) {
	var d recreationProposal
	if err := decodeCloudAgentJSONObject(call.Function.Arguments, &d); err != nil {
		return nil, cloudAgentJSONArgumentError(err)
	}
	if os.Getenv("STUDIO_RECREATION_DATA") == "" || !cloudAgentToolAllowed(state.Request, "recreate_video") {
		return nil, BadAuthRequest("请从 Studio 画布发起视频复刻")
	}
	if len(d.ImageNodes) < 1 || len(d.ImageNodes) > 9 || strings.TrimSpace(d.Prompt) == "" || (d.Mode != "motion_transfer" && d.Mode != "object_swap") {
		return nil, BadAuthRequest("需要原视频、人物或物体图片和修改要求")
	}
	c, err := repo.CanvasProjectForUser(user, state.Request.CanvasID)
	if err != nil {
		return nil, err
	}
	doc, err := creationDocument(c.PayloadJSON)
	if err != nil {
		return nil, err
	}
	nodes := map[string]map[string]any{}
	for _, node := range creationMaps(doc["nodes"]) {
		nodes[stringValue(node["id"])] = node
	}
	var ids []string
	for index, nodeID := range append([]string{d.VideoNode}, d.ImageNodes...) {
		node := nodes[nodeID]
		if node == nil {
			return nil, BadAuthRequest("所选素材不存在或重复")
		}
		ref, _, err := cloudAgentMediaReference(repo, user, c.ProjectID, node)
		if err != nil {
			return nil, err
		}
		want := "image/"
		if index == 0 {
			want = "video/"
		}
		if !strings.HasPrefix(stringValue(ref["mimeType"]), want) {
			return nil, BadAuthRequest("请核对原片和参考图类型")
		}
		ids = append(ids, strings.TrimPrefix(stringValue(ref["storageKey"]), "resource:"))
		delete(nodes, nodeID)
	}
	if d.Video == "" {
		d.Video = "seedance-2.0-ch04"
	}
	if !recreationVideoModel.MatchString(d.Video) {
		return nil, BadAuthRequest("请选择支持视频参考的 Seedance 2.0 或 Mini")
	}
	d.Image = recreationImageModel(d.Image)
	key := "vr-" + creationHash([]any{user, state.RuntimeRunID, d, ids})[:40]
	return map[string]any{
		"submitted": false, "videoBound": true, "referenceImageCount": len(ids) - 1,
		"proposal": map[string]any{"commandId": key, "source": ids[0], "identity": ids[1],
			"referenceImageIds": ids[1:], "mode": d.Mode, "prompt": d.Prompt, "video": d.Video,
			"image": d.Image, "resolution": "720p", "canvasId": c.ID},
	}, nil
}
