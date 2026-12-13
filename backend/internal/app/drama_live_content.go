package app

import (
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"strings"

	"yingce/backend/internal/model"
)

// A read-only projection of persisted task output. Preview keys are never
// business asset/shot IDs, and reading progress cannot dispatch or adopt work.
type DramaLiveItem struct {
	Kind  string `json:"kind"`
	Title string `json:"title"`
	Text  string `json:"text"`
}

type DramaLiveJob struct {
	Job       DramaJobView    `json:"job"`
	Items     []DramaLiveItem `json:"items"`
	Text      string          `json:"text,omitempty"`
	ReadError string          `json:"readError,omitempty"`
}

type DramaLiveContent struct {
	Jobs    []DramaLiveJob `json:"jobs"`
	HasMore bool           `json:"hasMore"`
}

func (s *Service) DramaLiveContent(userID, projectID string) (*DramaLiveContent, error) {
	active, err := s.DramaJobs(userID, projectID, 200, "", "active")
	if err != nil {
		return nil, err
	}
	failed, err := s.DramaJobs(userID, projectID, 12, "", "failed")
	if err != nil {
		return nil, err
	}
	out := &DramaLiveContent{Jobs: []DramaLiveJob{}, HasMore: active.NextCursor != "" || failed.NextCursor != ""}
	seen := map[string]bool{}
	for _, job := range append(active.Jobs, failed.Jobs...) {
		key := job.Kind + "|" + job.EpisodeID + "|" + job.ShotID + "|" + job.CastID
		if job.Status == model.DramaJobFailed {
			if seen[key] {
				continue
			}
			current, err := s.dramaLiveFailureCurrent(projectID, job)
			if errors.Is(err, gorm.ErrRecordNotFound) {
				continue
			}
			if err != nil {
				return nil, err
			}
			if !current {
				continue
			}
		}
		seen[key] = true
		view := DramaLiveJob{Job: job, Items: []DramaLiveItem{}}
		switch job.Kind {
		case model.DramaJobBible, model.DramaJobPlan, model.DramaJobCastExtract, model.DramaJobScript, model.DramaJobSegmentPrompt, model.DramaJobPromptCandidate:
			if job.TaskID != "" {
				replay, readErr := s.TaskTextReplay(userID, job.TaskID, 0)
				if readErr != nil {
					view.ReadError = "生成内容暂时无法读取，任务状态仍保留"
				} else {
					text := firstNonEmpty(replay.FinalText, replay.TextDraft)
					if text == "" {
						var b strings.Builder
						for {
							for _, delta := range replay.Deltas {
								b.WriteString(delta.Content)
							}
							if len(replay.Deltas) < 1000 {
								break
							}
							replay, readErr = s.TaskTextReplay(userID, job.TaskID, replay.Deltas[len(replay.Deltas)-1].Sequence)
							if readErr != nil {
								view.ReadError = "部分生成内容读取失败"
								break
							}
						}
						text = b.String()
					}
					if job.Kind == model.DramaJobSegmentPrompt || job.Kind == model.DramaJobPromptCandidate {
						view.Text = text
					} else {
						view.Items = dramaLiveItems(text)
					}
				}
			}
		}
		out.Jobs = append(out.Jobs, view)
	}
	return out, nil
}

// Historical failures remain in the queue. A repaired object must not appear
// blocked again just because an earlier attempt failed.
func (s *Service) dramaLiveFailureCurrent(projectID string, job DramaJobView) (bool, error) {
	switch job.Kind {
	case model.DramaJobCastImage:
		row, err := s.repo.DramaJob(projectID, job.ID)
		if err != nil {
			return false, err
		}
		cast, err := s.repo.DramaCast(projectID, row.CastID)
		if err != nil {
			return false, err
		}
		return cast.ImageStatus == model.DramaMediaFailed, nil
	case model.DramaJobSegmentPrompt, model.DramaJobSegmentVideo:
		segment, err := s.repo.DramaSegment(projectID, job.ShotID)
		if err != nil {
			return false, err
		}
		if job.Kind == model.DramaJobSegmentPrompt {
			return segment.PromptStatus == model.DramaMediaFailed || segment.PromptStatus == model.DramaPromptConflict, nil
		}
		return segment.VideoStatus == model.DramaMediaFailed, nil
	case model.DramaJobScript, model.DramaJobCastExtract:
		episode, err := s.repo.DramaEpisode(projectID, job.EpisodeID)
		if err != nil {
			return false, err
		}
		return episode.Error != "", nil
	default:
		return false, nil
	}
}

// Decode only complete values from a partial JSON document. An incomplete
// trailing item stays pending; braces/escapes inside strings are JSON-decoded.
func dramaLiveItems(text string) []DramaLiveItem {
	items := []DramaLiveItem{}
	start := strings.Index(text, "{")
	if start < 0 {
		return items
	}
	decoder := json.NewDecoder(strings.NewReader(text[start:]))
	if _, err := decoder.Token(); err != nil {
		return items
	}
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			break
		}
		kind, _ := key.(string)
		switch kind {
		case "characters", "scenes", "props", "shots", "episodes":
			token, err := decoder.Token()
			if err != nil || token != json.Delim('[') {
				return items
			}
			for decoder.More() {
				var row map[string]json.RawMessage
				if decoder.Decode(&row) != nil {
					return items
				}
				get := func(key string) string { var value string; _ = json.Unmarshal(row[key], &value); return value }
				lines := []string{}
				for _, field := range []string{"description", "appearance", "synopsis", "action", "dialogue", "imagePrompt"} {
					if value := get(field); value != "" {
						lines = append(lines, value)
					}
				}
				items = append(items, DramaLiveItem{Kind: kind, Title: firstNonEmpty(get("name"), get("title"), get("scene"), get("speaker")), Text: strings.Join(lines, "\n")})
			}
			if _, err := decoder.Token(); err != nil {
				return items
			}
		default:
			var value json.RawMessage
			if decoder.Decode(&value) != nil {
				return items
			}
			if kind == "logline" || kind == "tone" || kind == "worldAnchor" || kind == "visualRules" {
				var line string
				if json.Unmarshal(value, &line) == nil && line != "" {
					items = append(items, DramaLiveItem{Kind: kind, Text: line})
				}
			}
		}
	}
	return items
}
