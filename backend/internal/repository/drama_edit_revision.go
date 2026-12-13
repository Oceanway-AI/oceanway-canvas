package repository

import (
	"errors"
	"fmt"
	"sort"

	"gorm.io/gorm/clause"
	"yingce/backend/internal/model"
)

var ErrInvalidDramaRevision = errors.New("invalid drama edit revision")

type DramaRevisionCheck struct {
	Kind     string
	ID       string
	Expected *int64
}

type DramaRevisionConflict struct {
	Kind     string
	ID       string
	Expected int64
	Current  int64
}

func (e *DramaRevisionConflict) Error() string {
	return fmt.Sprintf("drama %s %s revision changed: expected %d, current %d", e.Kind, e.ID, e.Expected, e.Current)
}

// WithDramaEditRevisions holds each checked row until the business mutation commits.
// Nil expectations retain the existing unversioned-call contract.
func (r *Repository) WithDramaEditRevisions(projectID string, checks []DramaRevisionCheck, fn func(*Repository) error) error {
	hasCheck := false
	for _, check := range checks {
		if check.Expected != nil {
			hasCheck = true
			if *check.Expected < 0 || check.ID == "" {
				return ErrInvalidDramaRevision
			}
		}
	}
	if !hasCheck {
		return fn(r)
	}
	return r.Transaction(func(tx *Repository) error {
		if _, err := tx.DramaProductionStatusForUpdate(projectID); err != nil {
			return err
		}
		ordered := append([]DramaRevisionCheck(nil), checks...)
		rank := map[string]int{"production": 0, "chapter": 1, "episode": 2, "cast": 3, "segment": 4}
		sort.Slice(ordered, func(i, j int) bool {
			if rank[ordered[i].Kind] != rank[ordered[j].Kind] {
				return rank[ordered[i].Kind] < rank[ordered[j].Kind]
			}
			return ordered[i].ID < ordered[j].ID
		})
		for _, check := range ordered {
			if check.Expected == nil {
				continue
			}
			var entity any
			key := "id"
			switch check.Kind {
			case "production":
				entity, key = &model.DramaProduction{}, "project_id"
			case "chapter":
				entity = &model.ProjectUnit{}
			case "episode":
				entity = &model.DramaEpisode{}
			case "segment":
				entity = &model.DramaSegment{}
			case "cast":
				entity = &model.DramaCast{}
			default:
				return ErrInvalidDramaRevision
			}
			var current struct{ Revision int64 }
			query := tx.db.Model(entity).Clauses(clause.Locking{Strength: "UPDATE"}).Select("revision").Where(key+" = ? AND project_id = ?", check.ID, projectID)
			if check.Kind == "chapter" {
				query = query.Where("kind = ?", model.ProjectUnitKindChapter)
			}
			if err := query.Take(&current).Error; err != nil {
				return err
			}
			if current.Revision != *check.Expected {
				return &DramaRevisionConflict{Kind: check.Kind, ID: check.ID, Expected: *check.Expected, Current: current.Revision}
			}
		}
		return fn(tx)
	})
}
