package app

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

var dramaTakeNumberedLabel = regexp.MustCompile(`^参考图[0-9]{1,3}$`)
var dramaTakeResourceID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)

type dramaTaskImage struct {
	ID         string `json:"id,omitempty"`
	Role       string `json:"role,omitempty"`
	StorageKey string `json:"storageKey,omitempty"`
	ResourceID string `json:"resourceId,omitempty"`
	Label      string `json:"label,omitempty"`
}

func studioVideoImageSlots(input canvasGenerationInput) []dramaTaskImage {
	labels := make(map[string]string)
	if input.Metadata["source"] == "drama_production" {
		// studioDecodeInput has already decoded metadata from JSON.
		bindings, _ := input.Metadata[dramaReferenceBindingsKey].([]any)
		for _, item := range bindings {
			binding, _ := item.(map[string]any)
			id, _ := binding["mediaId"].(string)
			label, _ := binding["label"].(string)
			if id != "" && dramaTakeNumberedLabel.MatchString(label) {
				labels[id] = label
			}
		}
	}
	slots := make([]dramaTaskImage, 0, len(input.ReferenceImages))
	for _, ref := range input.ReferenceImages {
		if ref.Role == "mask" {
			continue
		}
		slot := dramaTaskImage{ResourceID: strings.TrimPrefix(ref.StorageKey, "resource:"), Label: labels[ref.ID]}
		if cast, ok := strings.CutPrefix(ref.ID, "cast:"); ref.ID == "first-frame" || ok && dramaTakeResourceID.MatchString(cast) {
			slot.ID = ref.ID
		}
		switch ref.Role {
		case "reference_image", "first_frame", "last_frame":
			slot.Role = ref.Role
		}
		slots = append(slots, slot)
	}
	return slots
}

// Missing inputs remain unknown. Only immutable resource identifiers and labels are public.
func dramaTakeImages(input string) *[]DramaTakeImage {
	var data struct {
		Images   *[]dramaTaskImage `json:"referenceImages"`
		Metadata struct {
			Bindings []dramaReferenceBinding `json:"dramaReferenceBindings"`
		} `json:"metadata"`
	}
	if json.Unmarshal([]byte(input), &data) != nil || data.Images == nil {
		return nil
	}
	result := make([]DramaTakeImage, 0, len(*data.Images))
	labels := map[string]string{}
	for _, binding := range data.Metadata.Bindings {
		if dramaTakeNumberedLabel.MatchString(binding.Label) || binding.Label == dramaTailReferenceLabel {
			labels[binding.MediaID] = binding.Label
		}
	}
	for i, ref := range *data.Images {
		id := ref.ResourceID
		if key, found := strings.CutPrefix(ref.StorageKey, "resource:"); found {
			if id != "" && id != key {
				return nil
			}
			id = key
		}
		if !dramaTakeResourceID.MatchString(id) {
			return nil
		}
		image := DramaTakeImage{ResourceID: id, Label: labels[ref.ID], Tail: ref.ID == "first-frame"}
		if dramaTakeNumberedLabel.MatchString(ref.Label) {
			image.Label = ref.Label
		}
		if image.Tail && (ref.Role == "reference_image" || image.Label == dramaTailReferenceLabel) {
			image.Label = "开场参考"
		}
		if cast, ok := strings.CutPrefix(ref.ID, "cast:"); ok && dramaTakeResourceID.MatchString(cast) {
			image.CastID = cast
		}
		if image.Label == "" {
			switch {
			case image.Tail:
				image.Label = "上一段尾帧"
			case ref.Role == "first_frame":
				image.Label = "首帧"
			case ref.Role == "last_frame":
				image.Label = "尾帧"
			default:
				image.Label = fmt.Sprintf("参考图%d", i+1)
			}
		}
		result = append(result, image)
	}
	return &result
}
