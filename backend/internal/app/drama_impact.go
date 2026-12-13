package app

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"sort"

	"yingce/backend/internal/model"
)

type DramaCastImpactRequest struct {
	Limit  int
	Cursor string
}

type dramaCastImpactCursor struct {
	CastID   string `json:"castId"`
	Revision int64  `json:"revision"`
	Offset   int    `json:"offset"`
	Snapshot string `json:"snapshot"`
}

type DramaCastImpactItem struct {
	EpisodeID     string `json:"episodeId"`
	EpisodeNumber int    `json:"episodeNumber"`
	EpisodeTitle  string `json:"episodeTitle"`
	SegmentID     string `json:"segmentId"`
	Index         int    `json:"index"`
	Revision      int64  `json:"revision"`
	Effect        string `json:"effect"`
}

func (s *Service) dramaCastImpactPage(userID, projectID, castID string, req DramaCastImpactRequest) (map[string]any, error) {
	project, _, err := s.dramaForUser(userID, projectID)
	if err != nil {
		return nil, err
	}
	cast, err := s.repo.DramaCast(project.ID, castID)
	if err != nil {
		return nil, err
	}
	if req.Limit == 0 {
		req.Limit = 50
	}
	if req.Limit < 1 || req.Limit > 100 || len(req.Cursor) > 1024 {
		return nil, BadAuthRequest("影响清单分页参数无效")
	}
	offset := 0
	var cursor dramaCastImpactCursor
	if req.Cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(req.Cursor)
		if err != nil || json.Unmarshal(raw, &cursor) != nil || cursor.CastID != castID || cursor.Offset < 0 {
			return nil, BadAuthRequest("影响清单游标无效")
		}
		if cursor.Revision != cast.Revision {
			failure := NewAppError(409, "资产已变化，请重新读取影响清单")
			failure.Reason = "drama_impact_changed"
			return nil, failure
		}
		offset = cursor.Offset
	}
	shots, err := s.repo.DramaShotsReferencingCast(project.ID, castID)
	if err != nil {
		return nil, err
	}
	wanted := map[string]map[int]bool{}
	for _, shot := range shots {
		if wanted[shot.EpisodeID] == nil {
			wanted[shot.EpisodeID] = map[int]bool{}
		}
		wanted[shot.EpisodeID][shot.SegmentIndex] = true
	}
	episodes, err := s.repo.DramaEpisodes(project.ID)
	if err != nil {
		return nil, err
	}
	items := []DramaCastImpactItem{}
	for _, episode := range episodes {
		if wanted[episode.ID] == nil {
			continue
		}
		segments, err := s.repo.DramaSegments(episode.ID)
		if err != nil {
			return nil, err
		}
		for _, segment := range segments {
			if !wanted[episode.ID][segment.SegmentIndex] {
				continue
			}
			effect := "reference_input_changed"
			if segment.VideoResourceID != "" || segment.VideoStatus == model.DramaMediaRunning {
				effect = "video_may_be_stale"
			}
			items = append(items, DramaCastImpactItem{EpisodeID: episode.ID, EpisodeNumber: episode.Number, EpisodeTitle: episode.Title, SegmentID: segment.ID, Index: segment.SegmentIndex, Revision: segment.Revision, Effect: effect})
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].EpisodeNumber != items[j].EpisodeNumber {
			return items[i].EpisodeNumber < items[j].EpisodeNumber
		}
		return items[i].Index < items[j].Index
	})
	rawSnapshot, _ := json.Marshal(items)
	snapshot := fmt.Sprintf("%x", sha256.Sum256(rawSnapshot))
	if req.Cursor != "" && cursor.Snapshot != snapshot {
		failure := NewAppError(409, "引用对象已变化，请重新读取影响清单")
		failure.Reason = "drama_impact_changed"
		return nil, failure
	}
	if offset > len(items) {
		return nil, BadAuthRequest("影响清单游标超出范围")
	}
	end := min(offset+req.Limit, len(items))
	more, next := end < len(items), ""
	if more {
		raw, _ := json.Marshal(dramaCastImpactCursor{CastID: castID, Revision: cast.Revision, Offset: end, Snapshot: snapshot})
		next = base64.RawURLEncoding.EncodeToString(raw)
	}
	total := 0
	for _, segments := range wanted {
		total += len(segments)
	}
	return map[string]any{"segments": total, "episodes": len(wanted), "items": items[offset:end], "hasMore": more, "cursor": next, "complete": !more && total == len(items), "unresolved": total - len(items), "castRevision": cast.Revision}, nil
}
