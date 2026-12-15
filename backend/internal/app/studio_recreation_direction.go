package app

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"yingce/backend/internal/repository"
)

// A direction is an authored operation. The tool journal stores its arguments
// and the accepted, versioned inputs together. It cannot itself spend credits.
type recreationDirection struct {
	Key        string   `json:"key" description:"工程内唯一英文小写短名，可含数字和短横线"`
	Action     string   `json:"action" enum:"look,view,take,keep" description:"look 统一造型，view 原帧带景编辑，take 视频，keep 原样保留无目标段（target=false，images=[]，说明 @video1 用途）"`
	Frames     []int64  `json:"frames" description:"look、view 填一个已观察原帧的毫秒点；take、keep 可传空数组或段内勘片时间点"`
	Images     []string `json:"images" description:"有序节点 ID。look 传用户图，view 只传统一图，工具自动将原帧放图1。有目标的 take 首位统一图，其后是对应带景机位原件，可在最后追加提供的衔接帧；无目标传 []"`
	Evidence   string   `json:"evidence" description:"根据勘片说明出镜情况、视角和选用依据"`
	Prompt     string   `json:"prompt" description:"逐项引用 @image1 等，视频另引用 @video1。制图时图1为原帧，look 依据用户图生成纯白背景；view 以图1为底按图2只替换目标，保留原景、构图和遮挡。视频图1只定造型，图2起为替换构图和空间，视频定动作、节奏、机位、背景与声音。"`
	From       *int64   `json:"fromMs,omitempty" description:"take 的原片起点，毫秒，含"`
	Until      *int64   `json:"untilMs,omitempty" description:"take 的原片终点，毫秒，不含"`
	Target     *bool    `json:"target,omitempty" description:"take 是否有替换目标出现（局部也算）"`
	Continuity string   `json:"continuity,omitempty" description:"有目标的 take 必填：直接交给模型的全程变化与重入一致性、其他主体不变要求，将附在 prompt 之后"`
	RefFrom    *int64   `json:"referenceFromMs,omitempty" description:"take 必填。提供给模型的原片参考起点，含，覆盖取用范围"`
	RefUntil   *int64   `json:"referenceUntilMs,omitempty" description:"take 必填。原片参考终点，不含。短镜头自主选择不会引入歧义的上下文"`
	Persons    []bool   `json:"personReferences,omitempty" description:"take 必填。按 images 实际顺序，最后是视频，逐个判断输入素材中是否有人（含配角），与是否替换不同"`
	Offset     *int64   `json:"offsetFrames,omitempty"`
	BridgeMs   *int64   `json:"bridgeMs,omitempty"`
	IssueFrom  *int64   `json:"issueFromMs,omitempty"`
	IssueUntil *int64   `json:"issueUntilMs,omitempty"`
	Issue      string   `json:"issue,omitempty"`
}

// Editing has a separate tool schema; it cannot submit another generation.
type recreationEdit struct {
	Key        string   `json:"key" description:"回片节点名"`
	Action     string   `json:"action" enum:"select"`
	Frames     []int64  `json:"frames" description:"已查看的回片清晰帧毫秒点，非原片时间" minItems:"1"`
	Images     []string `json:"images" description:"已看过的统一造型节点，恰好一张"`
	Evidence   string   `json:"evidence" description:"回片所见与选择依据"`
	Offset     int64    `json:"offsetFrames" description:"回片取用的起始帧，从零起算"`
	BridgeMs   *int64   `json:"bridgeMs,omitempty" description:"下段确需连续动作时，填写已核实且最终取用内适合衔接的结束画面在回片中的毫秒点。明显错误、遮挡不明或不需要时省略"`
	IssueFrom  *int64   `json:"issueFromMs,omitempty" description:"剪后片段内问题起点毫秒，非全片时间"`
	IssueUntil *int64   `json:"issueUntilMs,omitempty" description:"剪后片段内问题终点毫秒，不含"`
	Issue      string   `json:"issue,omitempty" description:"剪后仍存在的明显穿帮，优先标出原人物或旧造型闪回。轻微差异忽略。未发现则省略时间及此项"`
}

var recreationName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,47}$`)
var recreationRef = regexp.MustCompile(`(?i)@(image|video)([0-9]+)`)

// Pi may combine cuts and extend the reference beyond the editorial window.
// Only the actual take determines whether the replacement is mandatory.
func (d recreationDirection) checkReference(r *RecreationContext) error {
	if len(r.Shots) == 0 {
		return nil
	}
	a, b := *d.From, *d.Until
	if r.FPS < 1 || r.FPS > 120 || r.MinRef < 0 || r.MaxRef < r.MinRef || b > r.SourceDuration {
		return BadAuthRequest("请检查原片时间和所选模型规格")
	}
	hasTarget := false
	for _, shot := range r.Shots {
		start, end := max(a, shot.From), min(b, shot.Until)
		if start >= end {
			continue
		}
		if shot.Target {
			hasTarget = true
			break
		}
	}
	if hasTarget != *d.Target {
		return BadAuthRequest("取用区间与勘片记录的目标出镜情况不符")
	}
	if d.Action == "keep" {
		return nil
	}
	lo, hi := *d.RefFrom, *d.RefUntil
	if hi > r.SourceDuration || hi-lo > r.MaxRef+1 || hi-lo+1 < r.MinRef {
		return BadAuthRequest(fmt.Sprintf("参考片段须在原片内，时长 %d–%d 毫秒。生成时长不是参考时长", r.MinRef, r.MaxRef))
	}
	return nil
}

func cloudAgentHandleHypitDirect(repo *repository.Repository, userID string, state *cloudAgentRuntime, call cloudAgentCall, _ ...*Service) (any, error) {
	var d recreationDirection
	if err := decodeCloudAgentJSONObject(call.Function.Arguments, &d); err != nil {
		return nil, cloudAgentJSONArgumentError(err)
	}
	r := state.Request.Recreation
	if r != nil && len(r.ReviewGroup) > 0 {
		pairs, ok := r.ReviewGroup[d.Key]
		if !ok || r.Stage != "edit" || len(pairs) == 0 {
			return nil, BadAuthRequest("请指定本批次的实际回片节点")
		}
		one := *r
		one.Source, one.Views, one.ReviewPairs = d.Key, []string{"source"}, pairs
		r = &one
	}
	if err := d.validate(r); err != nil {
		return nil, err
	}
	canvas, err := repo.CanvasProjectForUser(userID, state.Request.CanvasID)
	if err != nil {
		return nil, err
	}
	doc, err := creationDocument(canvas.PayloadJSON)
	if err != nil {
		return nil, err
	}
	keys := map[string]string{}
	for _, node := range creationMaps(doc["nodes"]) {
		id := stringValue(node["id"])
		if id != r.Source && !slices.Contains(d.Images, id) && !(len(r.ReviewPairs) > 0 && slices.Contains(r.Views, id)) {
			continue
		}
		ref, _, err := cloudAgentMediaReference(repo, userID, canvas.ProjectID, node)
		if err != nil {
			return nil, err
		}
		keys[id] = stringValue(ref["storageKey"])
	}
	if r.Stage == "direct" {
		// Input bindings are not visual observations. Resolve the actual canvas
		// resources in reference order; the worker pins these to its receipts.
		versions, err := d.inputVersions(r.Source, keys)
		if err != nil {
			return nil, err
		}
		return map[string]any{"accepted": true, "key": d.Key, "action": d.Action, "inputVersions": versions, "submitted": false}, nil
	}
	// Check what was in the model's last completed input. Pending parallel
	// inspections and stale node versions are not evidence of a visual review.
	active := map[string]bool{}
	for _, msg := range state.Canonical.Messages {
		if !cloudAgentIsInspectedImageMessage(msg) {
			continue
		}
		parts, _ := msg["content"].([]any)
		for _, part := range parts {
			p, _ := part.(map[string]any)
			url, _ := p["image_url"].(map[string]any)
			if key := stringValue(url["url"]); key != "" {
				active[creationHash(key)[:24]] = true
			}
		}
	}
	bound, err := d.bindViews(r, state.ImageViews, keys, active)
	if err != nil {
		return nil, err
	}
	result := map[string]any{"accepted": true, "key": d.Key, "action": d.Action, "evidenceVersions": bound, "submitted": false}
	if len(r.ReviewPairs) > 0 {
		originals, err := d.bindReview(r, state.ImageViews, keys, active)
		if err != nil {
			return nil, err
		}
		result["originalVersions"] = originals
	}
	return result, nil
}

type recreationInputVersion struct {
	NodeID  string `json:"nodeId"`
	Version string `json:"version"`
}

func (d recreationDirection) inputVersions(source string, keys map[string]string) ([]recreationInputVersion, error) {
	ids := append(slices.Clone(d.Images), source)
	versions := make([]recreationInputVersion, 0, len(ids))
	for _, id := range ids {
		if keys[id] == "" {
			return nil, BadAuthRequest("未找到当前制作素材：" + id)
		}
		versions = append(versions, recreationInputVersion{NodeID: id, Version: creationHash(keys[id])[:24]})
	}
	return versions, nil
}

func (d recreationDirection) bindReview(r *RecreationContext, seen []cloudAgentViewRecord, keys map[string]string, active map[string]bool) ([]cloudAgentViewRecord, error) {
	if r.Stage != "edit" || len(r.Views) != 1 {
		return nil, BadAuthRequest("回看对照缺少原片节点")
	}
	var source recreationDirection
	for _, pair := range r.ReviewPairs {
		if pair.SourceMs < 0 || pair.TakeMs < 0 || !slices.Contains(d.Frames, pair.TakeMs) {
			return nil, BadAuthRequest(fmt.Sprintf("请用 frameTimesMs 观察回片 %s 的 %d 毫秒，frames 列出该请求时刻", r.Source, pair.TakeMs))
		}
		source.Frames = append(source.Frames, pair.SourceMs)
	}
	return source.bindViews(&RecreationContext{Source: r.Views[0]}, seen, keys, active)
}

// "白底鞋" is a clothing detail, not an instruction about the backdrop.
var recreationWhiteBackground = regexp.MustCompile(`(?i)纯白(?:色)?(?:背景|底色|底)|白色背景|背景(?:为|是|用)?纯白|#ffffff|white (?:background|backdrop)|白底(?:图|人物|角色|机位|造型|仅|只|参考|不|用于|[，。；、,;.\s]|$)`)

func (d recreationDirection) bindViews(r *RecreationContext, seen []cloudAgentViewRecord, keys map[string]string, active map[string]bool) ([]cloudAgentViewRecord, error) {
	var bound []cloudAgentViewRecord
	for _, ms := range d.Frames {
		i := slices.IndexFunc(seen, func(v cloudAgentViewRecord) bool {
			return v.NodeID == r.Source && keys[v.NodeID] != "" && v.At != nil && (*v.At == ms || (v.SampledAt != nil && *v.SampledAt == ms)) && v.SourceVersion == creationHash(keys[v.NodeID])[:24] && active[v.Version]
		})
		if i < 0 {
			if r.Stage == "edit" {
				return nil, BadAuthRequest(fmt.Sprintf("请先用 frameTimesMs 核实回片节点 %s 的 %d 毫秒，或仅填写已看过的回片时间点", r.Source, ms))
			}
			return nil, BadAuthRequest(fmt.Sprintf("请先用 frameTimesMs 回看当前原片 %d 毫秒的清晰帧，收到画面后再定稿", ms))
		}
		bound = append(bound, seen[i])
	}
	for _, id := range d.Images {
		i := slices.IndexFunc(seen, func(v cloudAgentViewRecord) bool {
			return v.NodeID == id && keys[id] != "" && v.At == nil && !v.Overview && v.Version == creationHash(keys[id])[:24] && active[v.Version]
		})
		if i < 0 {
			return nil, BadAuthRequest("请先回看当前图像版本，再对照原帧制作：" + id)
		}
		bound = append(bound, seen[i])
	}
	return bound, nil
}

func (d recreationDirection) validate(r *RecreationContext) error {
	if r != nil && r.Stage == "edit" {
		if d.Action != "select" || d.Key != r.Source || d.Offset == nil || *d.Offset < 0 || len(d.Frames) == 0 || !slices.Equal(d.Images, []string{r.Look}) || strings.TrimSpace(d.Evidence) == "" {
			return BadAuthRequest("请查看回片清晰帧和统一造型，按指定回片节点提交取用起始帧和依据")
		}
		if d.IssueFrom != nil || d.IssueUntil != nil || d.Issue != "" {
			if d.IssueFrom == nil || d.IssueUntil == nil || *d.IssueFrom < 0 || *d.IssueUntil <= *d.IssueFrom || strings.TrimSpace(d.Issue) == "" {
				return BadAuthRequest("请给出剪后段内的有效问题时间及现象")
			}
		}
		if d.BridgeMs != nil && (*d.BridgeMs < 0 || !slices.Contains(d.Frames, *d.BridgeMs)) {
			return BadAuthRequest("衔接帧需要是本段实际看过的清晰回片帧")
		}
		return nil
	}
	if r == nil || !recreationName.MatchString(d.Key) || strings.TrimSpace(d.Evidence) == "" || strings.TrimSpace(d.Prompt) == "" {
		return BadAuthRequest("请填写英文短名、勘片依据与制作提示")
	}
	images := len(d.Images)
	if d.Action == "look" && !recreationWhiteBackground.MatchString(d.Prompt) {
		return BadAuthRequest("请在统一造型提示中指定纯白背景，画清替换后的主体和造型细节")
	}
	switch d.Action {
	case "look":
		if r.Stage != "look" || r.Look != "" || len(d.Frames) != 1 || !slices.Equal(d.Images, append([]string{r.Identity}, r.Views...)) {
			return BadAuthRequest("统一造型须使用本轮身份图")
		}
		images++
	case "view":
		if r.Stage != "views" || len(d.Frames) != 1 || !slices.Equal(d.Images, []string{r.Look}) {
			return BadAuthRequest("编辑机位图需要一个原帧时间和统一造型节点；原帧自动作为图1")
		}
		images++
	case "take", "keep":
		if r.Stage != "direct" || d.Target == nil || d.From == nil || d.Until == nil || *d.From < 0 || *d.Until <= *d.From {
			return BadAuthRequest("请在定稿阶段填写目标是否出镜与有效取用区间")
		}
		for _, t := range d.Frames {
			if t < *d.From || t >= *d.Until {
				return BadAuthRequest("机位观察点必须在本段取用区间内")
			}
		}
		if d.Action == "keep" && *d.Target {
			return BadAuthRequest("含替换目标的区间不能直接使用原片")
		}
		if d.Action == "take" && (d.RefFrom == nil || d.RefUntil == nil || *d.RefFrom < 0 || *d.RefFrom > *d.From || *d.RefUntil < *d.Until || len(d.Persons) != images+1) {
			return BadAuthRequest("请给出覆盖取用区间的 referenceFromMs、referenceUntilMs，以及每张图和最后一个视频的 personReferences 布尔数组")
		}
		if err := d.checkReference(r); err != nil {
			return err
		}
		if !*d.Target {
			if images != 0 || strings.TrimSpace(d.Continuity) != "" {
				return BadAuthRequest("无目标镜头不能引入目标造型")
			}
		} else {
			if images < 2 || d.Images[0] != r.Look || strings.TrimSpace(d.Continuity) == "" {
				return BadAuthRequest("图1须为统一造型，其后附对应带景机位图，并填写全程一致指令")
			}
			if r.MaxImages > 0 && images > r.MaxImages {
				return BadAuthRequest("参考图数量超过当前视频模型能力")
			}
			for i, id := range d.Images[1:] {
				if id != "" && id == r.Bridge && i > 0 && i == images-2 {
					continue
				}
				if !slices.Contains(r.Views, id) || slices.Contains(d.Images[:i+1], id) {
					return BadAuthRequest("只使用本次已生成且不重复的带景机位原件")
				}
			}
		}
	default:
		return BadAuthRequest("未知制作动作")
	}
	refs := map[string]bool{}
	for _, m := range recreationRef.FindAllStringSubmatch(d.Prompt+"\n"+d.Continuity, -1) {
		id, err := strconv.Atoi(m[2])
		if err != nil || id < 1 || (m[1] == "image" && id > images) || (m[1] == "video" && (id != 1 || (d.Action != "take" && d.Action != "keep"))) || m[0] != "@"+m[1]+strconv.Itoa(id) || m[1] != strings.ToLower(m[1]) {
			return BadAuthRequest("引用与实际图、视频序号不符：" + m[0])
		}
		refs[m[0]] = true
	}
	for i := 1; i <= images; i++ {
		if !refs[fmt.Sprintf("@image%d", i)] {
			return BadAuthRequest(fmt.Sprintf("提示词缺少 @image%d 的用途", i))
		}
	}
	if (d.Action == "take" || d.Action == "keep") && !refs["@video1"] {
		return BadAuthRequest("提示词缺少 @video1 的用途")
	}
	return nil
}
