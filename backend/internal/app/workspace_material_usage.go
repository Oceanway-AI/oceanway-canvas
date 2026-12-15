package app

import (
	"slices"
	"strings"

	"yingce/backend/internal/assets"
	"yingce/backend/internal/model"
)

type FreeCanvasUse struct {
	ID           string   `json:"id"`
	Title        string   `json:"title"`
	Nodes        []string `json:"nodes"`
	MaterialSync string   `json:"materialSync,omitempty"`
}

type MaterialUsagePage struct {
	FreeCanvases []FreeCanvasUse      `json:"freeCanvases,omitempty"`
	Items        []MaterialProjectUse `json:"items"`
	NextCursor   string               `json:"nextCursor,omitempty"`
}

type MaterialProjectUse struct {
	MaterialSync string                  `json:"materialSync,omitempty"`
	Project      WorkspaceProjectSummary `json:"project"`
	Linked       bool                    `json:"linked"`
	Locations    []MaterialUseLocation   `json:"locations"`
	Incomplete   bool                    `json:"incomplete,omitempty"`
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
	if limit < 1 || limit > 25 || len(strings.TrimPrefix(after, "~")) > 80 || assetID == "" {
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
	freeCursor, freeOnly := strings.CutPrefix(after, "~")
	var rows []model.Project
	if !freeOnly {
		freeCursor = ""
		rows, err = s.repo.MaterialUsageProjects(user, asset.ID, resource, after, limit+1)
		if err != nil {
			return page, err
		}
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
			nodes, err := materialUseNodes(canvas.PayloadJSON, assetID, resource)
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
			use.MaterialSync, err = s.repo.MaterialProjectState(user, p.HomeSite, p.ID)
			if err != nil {
				return page, err
			}
			page.Items = append(page.Items, use)
		}
	}
	if page.NextCursor != "" {
		return page, nil
	}
	// The second cursor range contains standalone canvases, never synthetic works.
	left := limit - len(rows)
	free, err := s.repo.FreeMaterialCanvases(user, assetID, resource, freeCursor, left+1)
	if err != nil {
		return page, err
	}
	if len(free) > left {
		free = free[:left]
		if left > 0 {
			freeCursor = free[left-1].ID
		}
		page.NextCursor = "~" + freeCursor
	}
	for _, c := range free {
		nodes, e := materialUseNodes(c.PayloadJSON, assetID, resource)
		if e != nil {
			return page, e
		}
		if len(nodes) == 0 {
			continue
		}
		state, e := s.repo.MaterialProjectState(user, model.ProjectHomeStudio, c.ID)
		if e != nil {
			return page, e
		}
		page.FreeCanvases = append(page.FreeCanvases, FreeCanvasUse{ID: c.ID, Title: c.Title, Nodes: nodes, MaterialSync: state})
	}
	return page, nil
}

func materialUseNodes(payload, asset, resource string) ([]string, error) {
	nodes, err := canvasAssetNodes(payload, asset)
	if err != nil || resource == "" {
		return nodes, err
	}
	refs, err := assets.CollectDocumentResourceReferences(payload)
	if err != nil {
		return nil, err
	}
	for _, r := range refs {
		if r.ResourceID == resource && r.NodeID != "" {
			nodes = append(nodes, r.NodeID)
		}
	}
	slices.Sort(nodes)
	return slices.Compact(nodes), nil
}
