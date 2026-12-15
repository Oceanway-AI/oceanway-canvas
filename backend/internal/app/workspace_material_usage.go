package app

import (
	"strings"
	"yingce/backend/internal/model"
)

type MaterialUsagePage struct {
	Items      []MaterialProjectUse `json:"items"`
	NextCursor string               `json:"nextCursor,omitempty"`
}

type MaterialProjectUse struct {
	Project    WorkspaceProjectSummary `json:"project"`
	Linked     bool                    `json:"linked"`
	Locations  []MaterialUseLocation   `json:"locations"`
	Incomplete bool                    `json:"incomplete,omitempty"`
}

type MaterialUseLocation struct {
	Kind           string `json:"kind"`
	Name           string `json:"name,omitempty"`
	AssetVersionID string `json:"assetVersionId,omitempty"`
	CanvasID       string `json:"canvasId,omitempty"`
	NodeID         string `json:"nodeId,omitempty"`
	ShotID         string `json:"shotId,omitempty"`
	CastID         string `json:"castId,omitempty"`
	EpisodeID      string `json:"episodeId,omitempty"`
	EpisodeNumber  int    `json:"episodeNumber,omitempty"`
	SegmentID      string `json:"segmentId,omitempty"`
	SegmentIndex   int    `json:"segmentIndex"`
	TakeID         string `json:"takeId,omitempty"`
	Version        int    `json:"version,omitempty"`
	Position       int    `json:"position,omitempty"`
	ResourceID     string `json:"resourceId,omitempty"`
}

func (s *Service) WorkspaceMaterialUsage(user, assetID, after string, limit int) (MaterialUsagePage, error) {
	page := MaterialUsagePage{Items: []MaterialProjectUse{}}
	if limit < 1 || limit > 25 || len(after) > 80 || assetID == "" {
		return page, BadAuthRequest("素材查询范围无效")
	}
	asset, err := s.repo.AssetForUser(user, assetID)
	if err != nil {
		return page, err
	}
	key, _, _, _ := projectAssetPreview(asset.PayloadJSON)
	resource, bound := strings.CutPrefix(key, "resource:")
	if !bound || !dramaTakeResourceID.MatchString(resource) {
		resource = ""
	}
	rows, err := s.repo.MaterialUsageProjects(user, asset.ID, resource, after, limit+1)
	if err != nil {
		return page, err
	}
	if len(rows) > limit {
		page.NextCursor = rows[limit-1].ID
		rows = rows[:limit]
	}
	for _, p := range rows {
		linked, err := s.repo.ProjectAssetLinked(p.ID, assetID)
		if err != nil {
			return page, err
		}
		use := MaterialProjectUse{Project: workspaceProjectSummary(p), Linked: linked, Locations: []MaterialUseLocation{}}
		canvases, err := s.repo.ProjectCanvasDocuments(user, p.ID)
		if err != nil {
			return page, err
		}
		for _, canvas := range canvases {
			nodes, err := canvasAssetNodes(canvas.PayloadJSON, assetID)
			if err != nil {
				use.Incomplete = true
				continue
			}
			for _, id := range nodes {
				use.Locations = append(use.Locations, MaterialUseLocation{Kind: "canvas", CanvasID: canvas.ID, NodeID: id, Name: canvas.Title})
			}
		}
		shots, err := s.repo.MaterialShotUses(p.ID, assetID)
		if err != nil {
			return page, err
		}
		for _, shot := range shots {
			use.Locations = append(use.Locations, MaterialUseLocation{Kind: "shot", ShotID: shot.ID, Name: shot.Title, AssetVersionID: shot.AssetVersionID})
		}
		if p.Type == model.ProjectTypeShortDrama {
			if err := s.dramaMaterialLocations(user, assetID, resource, &use); err != nil {
				return page, err
			}
		}
		if use.Linked || len(use.Locations) > 0 {
			page.Items = append(page.Items, use)
		}
	}
	return page, nil
}
