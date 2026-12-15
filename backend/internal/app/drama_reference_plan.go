package app

import (
	"slices"
	"strings"

	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
	"yingce/backend/internal/protocol"
)

// Native operations have separate input contracts. A pending opening frame
// takes the same slot as a ready one, even during script planning.
type dramaImagePlan struct {
	operation                       string
	modelMax, capacity              int
	tailAsReference, settingLimited bool
}

func (p dramaVideoProfile) imagePlan(settings DramaSettings, continuation, hasAssets, custom bool) dramaImagePlan {
	plan := dramaImagePlan{operation: "text_to_video"}
	if p.video == nil {
		return plan
	}
	if continuation {
		multi := p.tailFrameMode() == protocol.DramaTailFrameReference
		plan.operation = p.tailFrameOperation(multi && hasAssets && p.video.maxImagesFor("reference_to_video") > 1)
		plan.tailAsReference = multi && plan.operation == "reference_to_video"
	} else if p.supports("reference_to_video") {
		plan.operation = "reference_to_video"
	}
	if plan.operation == "text_to_video" {
		return plan
	}
	plan.modelMax = max(0, p.video.maxImagesFor(plan.operation))
	if continuation && plan.operation == "image_to_video" {
		plan.modelMax = min(plan.modelMax, 1)
	}
	plan.capacity = plan.modelMax
	if continuation {
		plan.capacity = max(0, plan.capacity-1)
	}
	if !custom && settings.ReferenceLimit > 0 && settings.ReferenceLimit < plan.capacity {
		plan.capacity = settings.ReferenceLimit
		plan.settingLimited = true
	}
	return plan
}

func (p dramaVideoProfile) scriptReferenceLimits(settings DramaSettings) production.ScriptReferenceLimits {
	first := p.imagePlan(settings, false, true, false)
	next := p.imagePlan(settings, true, true, false)
	return production.ScriptReferenceLimits{
		Enabled: p.video != nil, ModelMax: first.modelMax, Independent: first.capacity,
		Continue: !settings.parallelVideo(), AcrossScenes: settings.VideoContinuity != DramaContinuityScene,
		WithTail: next.capacity, TailMax: next.modelMax,
	}
}

func dramaReferenceReady(ref DramaSegmentReference, casts map[string]model.DramaCast) bool {
	if ref.CastID == "" {
		return ref.ResourceID != ""
	}
	cast := casts[ref.CastID]
	return cast.ImageStatus == model.DramaMediaReady && cast.ImageResourceID != ""
}

// A transient model selection shares the existing quote request. Never
// send the compiled prompt or an execution token in the plan.
func (r DramaSegmentRequest) referencePlan() map[string]any {
	attached, reserved, textOnly := 0, 0, 0
	if r.FirstFrameResourceID != "" {
		attached++
	} else if r.FirstFramePending {
		reserved++
	}
	for _, ref := range r.References {
		if ref.Sent {
			attached++
		} else if r.Operation != "" {
			textOnly++
		}
	}
	return map[string]any{
		"operation": r.Operation, "modelMaxImages": r.ModelMaxImages, "referenceCapacity": r.ReferenceCapacity,
		"attachedImageCount": attached, "reservedImageCount": reserved, "textOnlyCount": textOnly,
		"referenceLimited": r.ReferenceLimited, "referenceAttachmentsOnly": r.ReferenceAttachmentsOnly,
		"firstFramePending": r.FirstFramePending, "firstFrameResourceId": r.FirstFrameResourceID,
		"tailFrameAsReference": r.TailFrameAsReference, "references": r.References, "warning": r.Warning,
	}
}

// Select slots separately from the editor list. Neither a change in model nor
// a newly available image may change the identity of a numbered reference.
func (p dramaImagePlan) selectImages(draft dramaSegmentDraft, segment model.DramaSegment, casts map[string]model.DramaCast, speakers *production.CastIndex) []bool {
	refs := draft.view.Request.References
	selected := make([]bool, len(refs))
	if p.capacity == 0 {
		return selected
	}
	ready := make([]int, 0, len(refs))
	for i, ref := range refs {
		if dramaReferenceReady(ref, casts) {
			ready = append(ready, i)
		}
	}
	if draft.view.ReferenceMode != "custom" && len(ready) > p.capacity {
		mentioned := dramaPromptReferenceLabels(firstNonEmpty(segment.VideoPromptOverride, segment.VideoPrompt))
		speaking := map[string]bool{}
		if speakers == nil {
			speakers = dramaSpeakerIndex(casts)
		}
		for _, shot := range draft.shots {
			if strings.TrimSpace(shot.Dialogue) != "" && !production.IsNarrator(shot.Speaker) {
				if id, ok := speakers.Lookup(shot.Speaker); ok {
					speaking[id] = true
				}
			}
		}
		ranks := make([]int, len(refs))
		for _, i := range ready {
			ref := refs[i]
			if slices.Contains(mentioned, ref.Label) {
				continue
			}
			cast := casts[ref.CastID]
			if base, ok := casts[cast.ParentID]; ok {
				cast = base
			}
			switch {
			case ref.Kind == "character" && (speaking[cast.ID] || dramaLead(cast.Role)):
				ranks[i] = 1
			case ref.Kind == "scene":
				ranks[i] = 2
			case ref.Kind == "prop" && dramaActionProp(cast, draft.shots):
				ranks[i] = 3
			default:
				ranks[i] = 4
			}
		}
		slices.SortStableFunc(ready, func(a, b int) int { return ranks[a] - ranks[b] })
	}
	for _, i := range ready[:min(len(ready), p.capacity)] {
		selected[i] = true
	}
	return selected
}

func dramaLead(role string) bool {
	role = strings.ToLower(strings.TrimSpace(role))
	role, _, _ = strings.Cut(role, "（")
	role, _, _ = strings.Cut(role, "(")
	switch strings.TrimSpace(role) {
	case "lead", "main", "protagonist", "主演", "主角", "男主", "女主", "男主角", "女主角", "主要角色", "主人公", "主角之一", "男一号", "女一号", "男一", "女一":
		return true
	}
	return false
}

func dramaActionProp(prop model.DramaCast, shots []model.DramaShot) bool {
	names := append(decodeStringList(prop.AliasesJSON), prop.Name)
	for _, shot := range shots {
		if !slices.Contains(decodeStringList(shot.PropIDsJSON), prop.ID) {
			continue
		}
		for _, name := range names {
			if name != "" && (strings.Contains(shot.Action, name) || strings.Contains(shot.VideoPrompt, name)) {
				return true
			}
		}
	}
	return false
}
