package app

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

var errMaterialProjectIncomplete = errors.New("素材项目关联尚未核实")

func uniqueMaterialIDs(ids []string) []string {
	slices.Sort(ids)
	return slices.Compact(slices.DeleteFunc(ids, func(id string) bool { return id == "" }))
}

// A failed or partial read must never be published as a replacement. The
// wire document includes only title, verified route and exact Platform pins.
func buildMaterialProjectSnapshot(repo *repository.Repository, row model.StudioMaterialProject) (platformclient.ProjectSnapshot, error) {
	out := platformclient.ProjectSnapshot{Members: []platformclient.ProjectMember{}}
	if !studioMaterialID.MatchString(row.ProjectID) || row.UserID == "" || (row.Standalone && row.Product != model.ProjectHomeStudio) {
		return out, repository.ErrTaskStateConflict
	}
	if row.Removed {
		var last platformclient.ProjectSnapshot
		if err := json.Unmarshal([]byte(row.Snapshot), &last); err != nil {
			return out, err
		}
		out.Title, out.Path, out.Deleted = last.Title, last.Path, true
		return out, nil
	}
	files := map[string]struct{}{}
	visit := func(raw string) error { return assets.CollectOwnedDocumentReferences(raw, files) }
	src, err := repo.MaterialProjectSource(row, visit)
	if err != nil {
		return out, err
	}
	if row.Standalone {
		out.Title, out.Path = src.Canvases[0].Title, "/canvas/"+row.ProjectID
	} else {
		if !materialProjectSite(src.Project) {
			return out, repository.ErrTaskStateConflict
		}
		out.Title, out.Path = src.Project.Name, "/projects/"+row.ProjectID
	}
	if strings.TrimSpace(out.Title) == "" {
		return out, errMaterialProjectIncomplete
	}
	for _, c := range src.Canvases {
		if c.PayloadJSON == "" {
			continue
		}
		if err := visit(c.PayloadJSON); err != nil {
			return out, err
		}
		var doc materialCanvasDocument
		if err := json.Unmarshal([]byte(c.PayloadJSON), &doc); err != nil {
			return out, err
		}
		for _, node := range doc.Nodes {
			meta := node.Metadata
			if meta.AssetVersionID != "" {
				src.VersionIDs = append(src.VersionIDs, meta.AssetVersionID)
			} else {
				src.AssetIDs = append(src.AssetIDs, meta.AssetID, meta.CharacterAssetID)
			}
		}
	}
	media, err := repo.MaterialProjectAssets(row.UserID, uniqueMaterialIDs(src.AssetIDs), uniqueMaterialIDs(src.VersionIDs), visit)
	if err != nil {
		return out, err
	}
	for _, id := range append(src.ResourceIDs, media...) {
		if id != "" {
			files[id] = struct{}{}
		}
	}
	ids := assets.SortedIDs(files)
	for part := range slices.Chunk(ids, 500) {
		bound, err := repo.StudioBoundMaterialResources(row.UserID, part)
		if err != nil {
			return out, err
		}
		if len(bound) != len(part) {
			// Local-only resources have no Platform identity. A missing or pending
			// Platform resource is different: defer until its original binding settles.
			resources, err := repo.ResourcesForUserIDs(row.UserID, part)
			if err != nil {
				return out, err
			}
			if len(resources) != len(part) {
				return out, errMaterialProjectIncomplete
			}
			for _, res := range resources {
				if _, ok := bound[res.ID]; !ok && res.Provider == "platform" {
					return out, errMaterialProjectIncomplete
				}
			}
		}
		for _, item := range bound {
			ref := item.Reference
			if ref.OwnerID != row.UserID || ref.FileID == "" || ref.AssetID == "" || ref.VersionID == "" {
				return out, errMaterialProjectIncomplete
			}
			out.Members = append(out.Members, platformclient.ProjectMember{AssetID: ref.AssetID, VersionID: ref.VersionID})
		}
	}
	slices.SortFunc(out.Members, func(a, b platformclient.ProjectMember) int {
		if a.AssetID != b.AssetID {
			return strings.Compare(a.AssetID, b.AssetID)
		}
		return strings.Compare(a.VersionID, b.VersionID)
	})
	out.Members = slices.Compact(out.Members)
	if len(out.Members) > 10000 {
		return out, errMaterialProjectIncomplete
	}
	return out, nil
}
