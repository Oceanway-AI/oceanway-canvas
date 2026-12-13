package app

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

var dramaTakeNumberedLabel = regexp.MustCompile(`^参考图[0-9]{1,3}$`)
var dramaTakeResourceID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)

// Missing inputs remain unknown. Only immutable resource identifiers and labels are public.
func dramaTakeImages(input string) *[]DramaTakeImage {
	var data struct {
		Images *[]struct {
			ID         string
			Role       string
			StorageKey string
			ResourceID string
		} `json:"referenceImages"`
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
		if image.Tail && (ref.Role == "reference_image" || image.Label == dramaTailReferenceLabel) {
			image.Label = "开场参考"
		}
		if cast, ok := strings.CutPrefix(ref.ID, "cast:"); ok && dramaTakeResourceID.MatchString(cast) {
			image.CastID = cast
		}
		if image.Label == "" {
			if image.Tail {
				image.Label = "上一段尾帧"
			} else {
				image.Label = fmt.Sprintf("参考图%d", i+1)
			}
		}
		result = append(result, image)
	}
	return &result
}
