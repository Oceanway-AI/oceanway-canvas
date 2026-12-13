package app

import (
	"context"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type DramaCastEditCommandRequest struct {
	UpdateDramaCastRequest
	CommandID string `json:"commandId"`
	PreviewID string `json:"previewId,omitempty"`
}
type DramaSettingsEditCommandRequest struct {
	UpdateDramaSettingsRequest
	CommandID string `json:"commandId"`
	PreviewID string `json:"previewId,omitempty"`
}

func (s *Service) UpdateStudioDramaCastCommand(ctx context.Context, session platformclient.SessionContext, owner, projectID, castID string, req DramaCastEditCommandRequest) (out DramaEditCommandAccepted, failure error) {
	intent, row, replayed, err := s.beginDramaEditCommand(ctx, session, owner, projectID, projectID+"/"+castID, req.CommandID, "cast.edit", req)
	if err != nil {
		return out, err
	}
	if replayed {
		return dramaEditCommandView(row, true)
	}
	enteredApply := false
	defer func() {
		if failure != nil && !enteredApply {
			if saved, replay, e := s.settleDramaCommandRejection(ctx, intent, failure); e == nil {
				out, failure = dramaEditCommandView(saved, replay)
			} else {
				failure = e
			}
		}
	}()
	preview, err := s.bindDramaSavePreview(intent, req.PreviewID, saveActionRequest("cast.edit", DramaActionTarget{CastID: castID}, DramaSavePreviewInput{Cast: &req.UpdateDramaCastRequest}))
	if err != nil {
		return out, err
	}
	if err = dramaRequireEditVersion(req.ExpectedRevision); err != nil {
		return out, err
	}
	cast, err := s.repo.DramaCast(projectID, castID)
	if err != nil {
		return out, dramaLookupError(err)
	}
	if err = checkDramaReadRevision(projectID, "cast", castID, req.ExpectedRevision, cast.Revision); err != nil {
		return out, err
	}
	fields, err := prepareDramaCastFields(*cast, req.UpdateDramaCastRequest)
	if err != nil {
		return out, err
	}
	enteredApply = true
	row, replayed, err = s.repo.WithContext(ctx).ApplyDramaCommand(intent, func(repo *repository.Repository) (repository.DramaCommandOutcome, error) {
		return s.applyDramaSavePreview(repo, projectID, preview, func(repo *repository.Repository) (repository.DramaCommandOutcome, error) {
			var result DramaEditResult
			err := repo.WithDramaEditRevisions(projectID, []repository.DramaRevisionCheck{{Kind: "cast", ID: castID, Expected: req.ExpectedRevision}}, func(tx *repository.Repository) error {
				if len(fields) > 0 {
					if err := tx.UpdateDramaCastFields(castID, fields); err != nil {
						return err
					}
				}
				if err := markDramaEditedLocally(tx, projectID, len(fields) > 0); err != nil {
					return err
				}
				current, err := tx.DramaCast(projectID, castID)
				if err != nil {
					return err
				}
				result = DramaEditResult{ObjectType: "cast", ObjectID: castID, Revision: current.Revision}
				return nil
			})
			if err != nil {
				return repository.DramaCommandOutcome{}, err
			}
			return dramaEditOutcome(projectID, result)
		})
	})
	return s.finishDramaEditCommand(intent, row, replayed, err)
}

func (s *Service) UpdateStudioDramaSettingsCommand(ctx context.Context, session platformclient.SessionContext, owner, projectID string, req DramaSettingsEditCommandRequest) (out DramaEditCommandAccepted, failure error) {
	intent, row, replayed, err := s.beginDramaEditCommand(ctx, session, owner, projectID, projectID, req.CommandID, "settings.edit", req)
	if err != nil {
		return out, err
	}
	if replayed {
		return dramaEditCommandView(row, true)
	}
	enteredApply := false
	defer func() {
		if failure != nil && !enteredApply {
			if saved, replay, e := s.settleDramaCommandRejection(ctx, intent, failure); e == nil {
				out, failure = dramaEditCommandView(saved, replay)
			} else {
				failure = e
			}
		}
	}()
	preview, err := s.bindDramaSavePreview(intent, req.PreviewID, saveActionRequest("settings.edit", DramaActionTarget{}, DramaSavePreviewInput{Settings: &req.UpdateDramaSettingsRequest}))
	if err != nil {
		return out, err
	}
	if err = dramaRequireEditVersion(req.ExpectedRevision); err != nil {
		return out, err
	}
	if req.BudgetMicrocredits != nil {
		return out, BadAuthRequest("本次整剧总额由 Platform 原预算管理，当前合同不支持修改总额")
	}
	production, err := s.repo.DramaProduction(projectID)
	if err != nil {
		return out, err
	}
	if err = checkDramaReadRevision(projectID, "production", projectID, req.ExpectedRevision, production.Revision); err != nil {
		return out, err
	}
	fields := map[string]any{}
	if req.Settings != nil {
		// Catalog expansion validates the same root outside a database transaction.
		// It can cache newly authorized choices, but cannot change budget or dispatch work.
		next, e := s.prepareDramaSettings(owner, production, *req.Settings)
		if e != nil {
			return out, e
		}
		encoded := encodeDramaSettings(next)
		if encoded != production.SettingsJSON {
			fields["settings_json"] = encoded
		}
	}
	enteredApply = true
	row, replayed, err = s.repo.WithContext(ctx).ApplyDramaCommand(intent, func(repo *repository.Repository) (repository.DramaCommandOutcome, error) {
		return s.applyDramaSavePreview(repo, projectID, preview, func(repo *repository.Repository) (repository.DramaCommandOutcome, error) {
			var result DramaEditResult
			err := repo.WithDramaEditRevisions(projectID, []repository.DramaRevisionCheck{{Kind: "production", ID: projectID, Expected: req.ExpectedRevision}}, func(tx *repository.Repository) error {
				current, err := tx.DramaProduction(projectID)
				if err != nil {
					return err
				}
				// Plan progress is worker-owned and can change without the edit revision.
				if req.Settings != nil {
					old, next := parseDramaSettings(current.SettingsJSON), req.Settings.normalized()
					if current.Stage != model.DramaStageBible && old.AspectRatio != next.AspectRatio {
						return dramaPreviewStale()
					}
					if current.PlanDone && (old.EpisodeMode != next.EpisodeMode || old.ChaptersPerEpisode != next.ChaptersPerEpisode) {
						return dramaPreviewStale()
					}
				}
				if len(fields) > 0 {
					if err := tx.UpdateDramaProduction(projectID, fields); err != nil {
						return err
					}
				}
				current, err = tx.DramaProduction(projectID)
				if err != nil {
					return err
				}
				result = DramaEditResult{ObjectType: "production", ObjectID: projectID, Revision: current.Revision}
				return nil
			})
			if err != nil {
				return repository.DramaCommandOutcome{}, err
			}
			return dramaEditOutcome(projectID, result)
		})
	})
	return s.finishDramaEditCommand(intent, row, replayed, err)
}
