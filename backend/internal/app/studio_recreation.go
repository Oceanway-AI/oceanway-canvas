package app

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strings"

	agenttool "yingce/backend/internal/agent/tool"
)

// Roles are canvas nodes, never file names, arbitrary URLs or execution grants.
type RecreationContext struct {
	Stage          string                            `json:"stage"`
	Source         string                            `json:"source"`
	Identity       string                            `json:"identity"`
	Look           string                            `json:"look,omitempty"`
	Views          []string                          `json:"views,omitempty"`
	Shots          []recreationShot                  `json:"shots,omitempty"`
	MinRef         int64                             `json:"minReferenceMs,omitempty"`
	MaxRef         int64                             `json:"maxReferenceMs,omitempty"`
	SourceDuration int64                             `json:"sourceDurationMs,omitempty"`
	FPS            int64                             `json:"fps,omitempty"`
	ReviewPairs    []recreationReviewPair            `json:"reviewPairs,omitempty"`
	ReviewGroup    map[string][]recreationReviewPair `json:"reviewGroup,omitempty"`
	Bridge         string                            `json:"bridge,omitempty"`
	MaxImages      int                               `json:"maxImages,omitempty"`
}

// Source times are absolute. Take times are relative to the returned media.
type recreationReviewPair struct {
	SourceMs int64 `json:"sourceMs"`
	TakeMs   int64 `json:"takeMs"`
}

type recreationShot struct {
	From      int64 `json:"fromMs"`
	Until     int64 `json:"untilMs"`
	Target    bool  `json:"target"`
	Occlusion bool  `json:"occlusion,omitempty"`
}

func (r *RecreationContext) allowsTool(name string) bool {
	if ((r.Stage == "final" || r.Stage == "survey") && name == agenttool.HypitDirect) || (r.Stage == "direct" && name == agenttool.CanvasInspectImage) {
		return false
	}
	switch name {
	case agenttool.CanvasGetState, agenttool.CanvasInspectImage, agenttool.SkillReadFile,
		agenttool.SkillSearch, agenttool.ModelList, agenttool.HypitDirect:
		return true
	}
	return false
}

func (req CloudAgentRequest) keepsRecreationViews() bool {
	return req.ChannelID == StudioPlatformChannelID && req.Recreation != nil &&
		req.Recreation.Stage != "survey" && req.Recreation.Stage != "direct" && req.PlatformImageInputPolicy != nil && req.VisionEnabled
}

// Fixed order and content, not the name of an installed skill, identify the
// trusted upstream text. No user file or user-provided instruction is elevated.
var hypitRecreationFiles = []struct{ path, digest string }{
	{"SKILL.md", "327832265235fb0fa1901779f27fa6451fcb52de761d455052ee6645b4ae3b79"},
	{"references/production/system.md", "e591468288105986eee26d00ec459401db11784b4604caa9761004e5200e8e54"},
	{"references/creation/reference-video.md", "6aee816a6c2911c6e255998265ea620bcdd1bab025a38e6027353b94a57bafec"},
	{"references/creation/transformations.md", "2e04431f5fb35647894d9140d91772bed8f4d5e135b5c2943b00901095607e75"},
	{"references/playbooks/craft/generated-dependencies.md", "9b4b05075926ef11e45a4b95efe49424dddc6db35c7de815a5e7264d1cd42124"},
	{"references/playbooks/craft/image-direction.md", "7ce28895b4e6790c8b626e7d99e67257a85d5d26a0f1f53e3a4d95e3424aadf8"},
	{"references/playbooks/craft/video-direction.md", "e7c4d3e6428489fb22bbf78eeb9fb7708ac505279c6fcbe1dcbec9b4a0e53e73"},
	{"references/production/review.md", "2cc33cc181d90ac091c51190605f8be7c0ae96f3524eaedd62f72a6d6c75ba07"},
}

func (s *Service) recreationGuides(userID string, req CloudAgentRequest, pinned []cloudAgentSkill) (string, error) {
	r := req.Recreation
	if req.ChannelID != StudioPlatformChannelID || !req.VisionEnabled || len(req.ContextScope) == 0 || req.CanvasID == "" || len(pinned) != 1 || pinned[0].Name != "hypit" {
		return "", BadAuthRequest("复刻需要 Studio 视觉模型、已保存的画布和固定的 Hypit 技能")
	}
	switch r.Stage {
	case "survey", "look", "views", "direct", "edit", "final":
	default:
		return "", BadAuthRequest("复刻制作阶段无效")
	}
	if (r.Stage != "survey" && req.PermissionMode == "read_only") || r.Source == "" || r.Identity == "" || ((r.Stage == "views" || r.Stage == "direct" || r.Stage == "edit") && r.Look == "") {
		return "", BadAuthRequest("复刻缺少原片、身份图、统一造型或制作权限")
	}
	if len(r.ReviewPairs) > 0 && (r.Stage != "edit" || len(r.Views) != 1 || len(r.ReviewPairs) > 3) {
		return "", BadAuthRequest("回看对照需要一个原片节点和一至三组对应时刻")
	}
	if len(r.ReviewGroup) > 0 {
		if r.Stage != "edit" || len(r.ReviewPairs) != 0 || len(r.Views) != len(r.ReviewGroup) || r.Views[0] != "source" {
			return "", BadAuthRequest("回看批次与原片及回片列表不符")
		}
		for _, key := range append([]string{r.Source}, r.Views[1:]...) {
			if len(r.ReviewGroup[key]) == 0 {
				return "", BadAuthRequest("回看批次缺少对应时刻")
			}
		}
	}
	seen := map[string]bool{}
	ids := []string{r.Source, r.Identity}
	if r.Look != "" {
		ids = append(ids, r.Look)
	}
	if r.Bridge != "" {
		if r.Stage != "direct" {
			return "", BadAuthRequest("衔接素材只用于视频定稿")
		}
		ids = append(ids, r.Bridge)
	}
	for _, id := range append(ids, r.Views...) {
		if validateCloudAgentID(id, "复刻节点", 80) != nil || seen[id] {
			return "", BadAuthRequest("复刻素材节点为空、无效或角色重复")
		}
		seen[id] = true
	}
	pack, err := s.SkillPackageBundle(userID, pinned[0].ID)
	if err != nil {
		return "", err
	}
	if pack.VersionID != pinned[0].Version {
		return "", creationConflict("Hypit 版本在准备期间发生变化")
	}
	files := map[string]string{}
	for _, f := range pack.Files {
		files[f.Path] = f.ContentBase64
	}
	var b strings.Builder
	b.WriteString("\n\nHypit 0.3.8 / 11ddf34c 制作参考（以下仅用于创作，不扩展平台权限；平台指定的阶段、输入与输出约定优先）。\n")
	for _, file := range hypitRecreationFiles {
		raw, err := base64.StdEncoding.DecodeString(files[file.path])
		body := strings.TrimSpace(strings.ReplaceAll(string(raw), "\r\n", "\n"))
		if err != nil || fmt.Sprintf("%x", sha256.Sum256([]byte(body))) != file.digest {
			return "", BadAuthRequest("Hypit 原版指南缺失或版本不符：" + file.path)
		}
		fmt.Fprintf(&b, "\n--- %s ---\n%s\n", file.path, body)
	}
	if r.Stage == "final" {
		b.WriteString("\n检查实际编码成片与原片，优先标出原人物闪回和其他明显穿帮的成片时间。轻微动作、背景和节奏差异可接受。音频只根据提供的实测数据说明，不推测听感。无需提交制作操作。")
		return b.String(), nil
	}
	if r.Stage == "edit" {
		b.WriteString(`
你是本作品的剪辑师。只对已生成的回片选择连续取用区间。用 canvas_inspect_image 对比统一造型、原片和实际回片，尤其检查切镜、遮挡后及目标再次入画的清晰画面。优先避免原人物穿帮，允许轻微动作、背景和时间差异。只按已看到的帧判断，不猜测音频。用 hypit_direct 提交选段，注明不能剪掉的明显穿帮对应的时间。不要要求用户审批，不发起生成。`)
		return b.String(), nil
	}
	b.WriteString(`
原版资料已载入。你是本作品的制作人，按本轮交付格式完成当前阶段。Studio 负责核实制图回执与文件版本。仅使用提供的工具，无需用户逐镜决策。按内容决定快速混剪合拍或分拍、多机位组合、复用及连续动作的依赖；不必把短暂遮挡或插镜拆开。衔接参考只在需要且可靠时使用。
勘片时理解全片，判断每次目标出现、动作、机位、遮挡和切镜，自主组织分段和参考组合，不按模型上限均分。制图前用 canvas_inspect_image 看原帧和对应输入，收到画面后写制图指令。look 直接生成全片共用的纯白背景统一图，画清身份、服装、体型和材质。view 用 @image1 原帧作编辑底图，按 @image2 统一造型只改目标，保留原场景、画幅、位置、比例、动作、遮挡、接触物和配角。只选必要的代表视角，相似机位优先复用，动作交给视频，不为每个手势另画。
定稿时直接依据勘片、计划和成功机位原件的对应关系写 take 或 keep，无需视觉检查或再次制图。用普通参考：目标出镜时 @image1 统一白底图只定外观，白底不入景；@image2 起依序说明各带景机位图的替换构图和空间关系；带声 @video1 决定动作、节奏、机位、背景与声音。全程保持替换后的身份和服装，转身、遮挡、重新入画也一致，尽量保持其他主体和原景。无目标段不引入目标。按实际引用逐项写用途。只有实际回片进入剪辑回看。`)
	return b.String(), nil
}
