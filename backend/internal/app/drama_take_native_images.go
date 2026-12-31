package app

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/repository"
)

type legacyTakeImages struct {
	images    []DramaTakeImage
	unordered bool
}

// Older native tasks only kept an alphabetically sorted, mixed-media protection
// index. Resolve that task's own immutable pins in bulk, never today's cast.
func (s *Service) legacyDramaTakeImages(userID string, tasks map[string]repository.DramaTakeTask) (map[string]legacyTakeImages, error) {
	index := map[string][]string{}
	var taskIDs, resourceIDs []string
	for id, task := range tasks {
		if task.PlatformGenerationRequest == "" || strings.Contains(task.InputJSON, `"referenceImages"`) {
			continue
		}
		var in struct {
			Mode   string          `json:"mode"`
			Images json.RawMessage `json:"referenceImages"`
			IDs    []string        `json:"referenceResourceIds"`
		}
		if json.Unmarshal([]byte(task.InputJSON), &in) != nil || in.Mode != "video" || in.Images != nil || len(in.IDs) == 0 {
			continue
		}
		index[id] = in.IDs
		taskIDs = append(taskIDs, id)
		resourceIDs = append(resourceIDs, in.IDs...)
	}
	if len(taskIDs) == 0 {
		return nil, nil
	}
	pins, err := s.repo.StudioBoundMaterialResources(userID, resourceIDs)
	if err != nil {
		return nil, err
	}
	rows, err := s.repo.DramaTakeMediaCommands(userID, taskIDs)
	if err != nil {
		return nil, err
	}
	commands := map[string]string{}
	for _, row := range rows {
		if row.CommandID == tasks[row.TaskID].PlatformGenerationRequest {
			commands[row.TaskID] = row.EnvelopeEncrypted
		}
	}
	out := map[string]legacyTakeImages{}
	for id, ids := range index {
		known := make(map[string]string)
		var images []DramaTakeImage
		complete := true
		for _, key := range ids {
			pin, ok := pins[key]
			if !ok || !dramaTakeResourceID.MatchString(key) {
				complete = false
				break
			}
			if pin.Resource.Kind != "image" {
				continue
			}
			uris, e := platformclient.MediaReferenceURIs([]platformclient.MediaReference{{AssetID: pin.Reference.AssetID, VersionID: pin.Reference.VersionID}})
			if e != nil {
				complete = false
				break
			}
			known[uris[0]] = key
			images = append(images, DramaTakeImage{ResourceID: key, Label: "参考图"})
		}
		if !complete || len(images) == 0 {
			continue
		}
		// Number images only if every original image can be matched in the
		// frozen request. Neither the request nor any URI leaves this service.
		task := tasks[id]
		var cmd platformclient.MediaCommand
		if s.decryptStudioValue(commands[id], &cmd) == nil && cmd.RequestID == task.PlatformGenerationRequest &&
			(cmd.ProductTaskID == task.ProjectID || cmd.ProductTaskID == id) && cmd.Model == task.Model {
			if ordered := nativeTakeImageOrder(cmd.NativeRequest, known); ordered != nil {
				out[id] = legacyTakeImages{images: ordered}
				continue
			}
		}
		out[id] = legacyTakeImages{images: images, unordered: true}
	}
	return out, nil
}

// ModelArk serializes image slots in content order. Only inspect typed media
// slots, never prompt text or arbitrary URL-like values in the request.
func nativeTakeImageOrder(raw json.RawMessage, known map[string]string) []DramaTakeImage {
	var body struct {
		Content []struct {
			Type  string `json:"type"`
			Role  string `json:"role"`
			Image struct {
				URL string `json:"url"`
			} `json:"image_url"`
		} `json:"content"`
	}
	if json.Unmarshal(raw, &body) != nil {
		return nil
	}
	seen := map[string]bool{}
	var images []DramaTakeImage
	n := 0
	for _, slot := range body.Content {
		if slot.Type != "image_url" {
			continue
		}
		id := known[slot.Image.URL]
		if id == "" {
			return nil
		}
		seen[id] = true
		image := DramaTakeImage{ResourceID: id}
		switch slot.Role {
		case "reference_image":
			n++
			image.Label = fmt.Sprintf("参考图%d", n)
		case "first_frame":
			image.Label = "首帧"
		case "last_frame":
			image.Label = "尾帧"
		default:
			return nil
		}
		images = append(images, image)
	}
	if len(seen) != len(known) {
		return nil
	}
	return images
}

func takeInputImages(task repository.DramaTakeTask, legacy map[string]legacyTakeImages) (*[]DramaTakeImage, bool) {
	if snapshot, ok := legacy[task.ID]; ok {
		return &snapshot.images, snapshot.unordered
	}
	if task.InputJSON == "" {
		return nil, false
	}
	return dramaTakeImages(task.InputJSON), false
}
