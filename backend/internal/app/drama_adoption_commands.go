package app

import (
	"context"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type DramaRestoreTakeCommandRequest struct {
	RestoreDramaSegmentTakeRequest
	CommandID               string `json:"commandId"`
	ExpectedEpisodeRevision *int64 `json:"expectedEpisodeRevision"`
}
type DramaAdoptVideoCommandRequest struct {
	AdoptDramaSegmentVideoRequest
	CommandID                  string                      `json:"commandId"`
	PreviewID                  string                      `json:"previewId,omitempty"`
	ExpectedEpisodeRevision    *int64                      `json:"expectedEpisodeRevision"`
	ExpectedProductionRevision *int64                      `json:"expectedProductionRevision,omitempty"`
	ExpectedSegments           []DramaActionSegmentVersion `json:"expectedSegments,omitempty"`
	DispatchPolicy             string                      `json:"dispatchPolicy"`
}
type DramaAdoptionResult struct {
	Adopted          bool                        `json:"adopted"`
	Restored         bool                        `json:"restored"`
	Unchanged        bool                        `json:"unchanged"`
	ResourceID       string                      `json:"resourceId"`
	TakeID           string                      `json:"takeId,omitempty"`
	SegmentID        string                      `json:"segmentId"`
	Revision         int64                       `json:"revision"`
	EpisodeRevision  int64                       `json:"episodeRevision"`
	Requeued         int                         `json:"requeued"`
	JobIDs           []string                    `json:"jobIds"`
	AffectedSegments []DramaActionSegmentVersion `json:"affectedSegments"`
	DispatchPolicy   string                      `json:"dispatchPolicy"`
}
type DramaAdoptionCommandAccepted struct {
	DramaAdoptionResult
	Command DramaCommandReceipt `json:"command"`
}

func dramaAdoptionCommandView(row *model.DramaCommand, replayed bool) (DramaAdoptionCommandAccepted, error) {
	if err := readDramaCommandRejection(row); err != nil {
		return DramaAdoptionCommandAccepted{}, err
	}
	var result DramaAdoptionResult
	if json.Unmarshal([]byte(row.ResultJSON), &result) != nil || result.ResourceID == "" || result.SegmentID == "" || result.JobIDs == nil {
		return DramaAdoptionCommandAccepted{}, NewAppError(500, "视频采用回执无法读取")
	}
	return DramaAdoptionCommandAccepted{DramaAdoptionResult: result, Command: dramaCommandView(row, replayed)}, nil
}

func (s *Service) RestoreStudioDramaSegmentTakeCommand(ctx context.Context, session platformclient.SessionContext, owner, projectID, episodeID string, index int, req DramaRestoreTakeCommandRequest) (DramaAdoptionCommandAccepted, error) {
	return s.runDramaAdoptionCommand(ctx, session, owner, projectID, episodeID, index, req.CommandID, "segment.take.restore", req, req.ExpectedEpisodeRevision, req.ExpectedRevision, req.ExpectedSegmentID, nil, nil, func() (*dramaSegmentAdoption, error) {
		return s.prepareDramaSegmentTakeRestore(owner, projectID, episodeID, index, req.RestoreDramaSegmentTakeRequest)
	}, req.TakeID, nil)
}

func (s *Service) AdoptStudioDramaSegmentVideoCommand(ctx context.Context, session platformclient.SessionContext, owner, projectID, episodeID string, index int, req DramaAdoptVideoCommandRequest) (DramaAdoptionCommandAccepted, error) {
	return s.runDramaAdoptionCommand(ctx, session, owner, projectID, episodeID, index, req.CommandID, "segment.video.adopt", req, req.ExpectedEpisodeRevision, req.ExpectedRevision, req.ExpectedSegmentID, req.ExpectedProductionRevision, req.ExpectedSegments, func() (*dramaSegmentAdoption, error) {
		if req.DispatchPolicy != DramaDispatchSelectedOnly {
			return nil, BadAuthRequest("视频采用仅支持明确选中的范围")
		}
		if req.Cascade {
			if err := dramaRequireEditVersion(req.ExpectedProductionRevision); err != nil {
				return nil, err
			}
		}
		return s.prepareDramaSegmentAdoption(owner, projectID, episodeID, index, req.AdoptDramaSegmentVideoRequest)
	}, "", &req)
}

func (s *Service) runDramaAdoptionCommand(ctx context.Context, session platformclient.SessionContext, owner, projectID, episodeID string, index int, commandID, operation string, input any, episodeVersion, segmentVersion *int64, segmentID string, productionVersion *int64, expected []DramaActionSegmentVersion, prepare func() (*dramaSegmentAdoption, error), takeID string, adoptionRequest *DramaAdoptVideoCommandRequest) (out DramaAdoptionCommandAccepted, failure error) {
	scope, intent, row, replayed, err := s.beginDramaTextCommand(ctx, session, owner, projectID, episodeID+"/"+itoa(index), commandID, operation, input)
	if err != nil {
		return out, err
	}
	if replayed {
		return dramaAdoptionCommandView(row, true)
	}
	defer func() {
		if failure == nil {
			return
		}
		recoveryCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if saved, replay, e := s.settleDramaCommandRejection(recoveryCtx, intent, failure); e == nil {
			out, failure = dramaAdoptionCommandView(saved, replay)
		} else {
			failure = e
		}
	}()
	if err := dramaRequireEditVersion(episodeVersion); err != nil {
		return out, err
	}
	if err := dramaRequireEditVersion(segmentVersion); err != nil {
		return out, err
	}
	if segmentID == "" {
		return out, BadAuthRequest("采用视频需要原片段标识")
	}
	plan, err := prepare()
	if err != nil {
		return out, err
	}
	checks := []repository.DramaRevisionCheck{{Kind: "episode", ID: episodeID, Expected: episodeVersion}, {Kind: "segment", ID: plan.segment.ID, Expected: segmentVersion}}
	if err := s.checkDramaStructureReadVersions(projectID, checks); err != nil {
		return out, err
	}
	cascade, err := s.dramaAdoptionCascadeScope(s.repo, plan)
	if err != nil {
		return out, err
	}
	if len(cascade) > 0 {
		if err := dramaRequireEditVersion(productionVersion); err != nil {
			return out, err
		}
		checks = append(checks, repository.DramaRevisionCheck{Kind: "production", ID: projectID, Expected: productionVersion})
		if len(cascade) != len(expected) {
			return out, BadAuthRequest("级联范围与读取时的后续视频段不一致")
		}
		for i, target := range cascade {
			if expected[i] != target {
				return out, dramaPreviewStale()
			}
			revision := target.Revision
			checks = append(checks, repository.DramaRevisionCheck{Kind: "segment", ID: target.ID, Expected: &revision})
		}
	}
	var preview *dramaActionPrepared
	if adoptionRequest != nil && (len(cascade) > 0 || adoptionRequest.PreviewID != "") {
		previewReq := adoptionCommandPreviewRequest(episodeID, index, *adoptionRequest)
		preview, err = s.prepareStudioDramaAdoptionPreview(ctx, scope, projectID, previewReq)
		if err != nil {
			return out, err
		}
		if err := s.validateDramaAdoptionPreview(scope, projectID, adoptionRequest.PreviewID, previewReq, preview); err != nil {
			return out, err
		}
		checks = preview.Checks
	}
	row, replayed, err = s.repo.WithContext(ctx).ApplyDramaCommand(intent, func(repo *repository.Repository) (repository.DramaCommandOutcome, error) {
		if len(cascade) > 0 {
			if _, err := s.lockDramaTextCommand(repo, scope, projectID); err != nil {
				return repository.DramaCommandOutcome{}, err
			}
		}
		result := DramaAdoptionResult{Adopted: !plan.unchanged(), Restored: plan.reuseTake && !plan.unchanged(), Unchanged: plan.unchanged(), ResourceID: plan.resource.ID, TakeID: takeID, SegmentID: plan.segment.ID, JobIDs: []string{}, AffectedSegments: cascade, DispatchPolicy: DramaDispatchSelectedOnly}
		if result.AffectedSegments == nil {
			result.AffectedSegments = []DramaActionSegmentVersion{}
		}
		err := repo.WithDramaEditRevisions(projectID, checks, func(tx *repository.Repository) error {
			if preview != nil {
				currentHash, err := s.dramaAdoptionSnapshotHash(tx, scope.Owner, plan, cascade)
				if err != nil {
					return err
				}
				if currentHash != preview.Token.SnapshotHash {
					return dramaPreviewStale()
				}
			}
			if len(cascade) > 0 {
				if err := s.validateDramaAdoptionCascade(tx, scope, plan, cascade); err != nil {
					return err
				}
			}
			if !plan.unchanged() {
				if _, err := writeDramaSegmentAdoption(tx, plan, index); err != nil {
					return err
				}
				if err := markDramaEditedLocally(tx, projectID, true); err != nil {
					return err
				}
			}
			if len(cascade) > 0 {
				indexes := make([]int, len(cascade))
				for i, segment := range cascade {
					indexes[i] = segment.Index
				}
				p, err := tx.DramaProduction(projectID)
				if err != nil {
					return err
				}
				episode, err := tx.DramaEpisode(projectID, episodeID)
				if err != nil {
					return err
				}
				jobs, err := queueDramaSegmentWorkTransaction(tx, p, episode, indexes, model.DramaJobSegmentVideo, nil, false, DramaDispatchSelectedOnly, nil, true)
				if err != nil {
					return err
				}
				for _, job := range jobs {
					result.JobIDs = append(result.JobIDs, job.ID)
				}
				result.Requeued = len(jobs)
			}
			segment, err := tx.DramaSegment(projectID, plan.segment.ID)
			if err != nil {
				return err
			}
			episode, err := tx.DramaEpisode(projectID, episodeID)
			if err != nil {
				return err
			}
			result.Revision, result.EpisodeRevision = segment.Revision, episode.Revision
			return nil
		})
		if err != nil {
			return repository.DramaCommandOutcome{}, dramaEditRevisionError(projectID, err)
		}
		raw, err := json.Marshal(result)
		return repository.DramaCommandOutcome{ProjectID: projectID, State: model.DramaCommandApplied, ResultJSON: string(raw)}, err
	})
	if err != nil {
		return out, dramaCommandError(err)
	}
	if !replayed {
		s.wakeDramaScheduler()
	}
	// Tail work stays outside the transaction. It is deterministic local media
	// processing and can be retried from the adopted resource after page loss.
	if current, e := s.repo.DramaSegment(projectID, plan.segment.ID); e == nil && current.VideoResourceID == plan.resource.ID && current.TailFrameResourceID == "" && !plan.unchanged() {
		_ = s.backfillDramaSegmentTail(owner, *current)
	}
	return dramaAdoptionCommandView(row, replayed)
}

func (s *Service) validateDramaAdoptionCascade(repo *repository.Repository, scope dramaCommandScope, plan *dramaSegmentAdoption, targets []DramaActionSegmentVersion) error {
	p, err := repo.DramaProduction(plan.project.ID)
	if err != nil {
		return err
	}
	episode, err := repo.DramaEpisode(plan.project.ID, plan.episode.ID)
	if err != nil {
		return err
	}
	settings := parseDramaSettings(p.SettingsJSON)
	root, err := repo.StudioExecution(scope.Owner, plan.project.ID)
	if err != nil {
		return err
	}
	var authority studioDramaAuthority
	if err := s.decryptStudioValue(root.EnvelopeEncrypted, &authority); err != nil {
		return Forbidden("原作品预算授权无法读取")
	}
	if err := validateDramaTextAuthority(&authority, scope); err != nil {
		return err
	}
	run := dramaRun{s: s, platformRun: &authority}
	rows, err := repo.DramaSegments(episode.ID)
	if err != nil {
		return err
	}
	shots, err := repo.DramaShots(episode.ID)
	if err != nil {
		return err
	}
	castRows, err := repo.DramaCasts(plan.project.ID)
	if err != nil {
		return err
	}
	casts := map[string]model.DramaCast{}
	for _, cast := range castRows {
		casts[cast.ID] = cast
	}
	drafts := buildDramaSegmentDrafts(settings, parseDramaBibleMeta(p.BibleJSON), shots, casts, rows)
	preparation := dramaSegmentPreparation{videoProfile: run.videoProfile, resource: func(id string) (*model.Resource, error) { return repo.ResourceForUser(scope.Owner, id) }, speakerIndex: dramaSpeakerIndex(casts)}
	selected := map[string]bool{plan.segment.ID: true}
	for _, target := range targets {
		selected[target.ID] = true
	}
	for _, target := range targets {
		segment, err := repo.DramaSegment(plan.project.ID, target.ID)
		if err != nil {
			return err
		}
		if segment.EpisodeID != episode.ID || segment.SegmentIndex != target.Index || !dramaPromptReady(*segment) || mediaBusyStatus(segment.VideoStatus) {
			return NewAppError(409, "级联视频范围的状态已变化，请重新核对")
		}
		choice := segmentVideoChoice(*segment, settings.Models.Video)
		media, ok := authority.Media[choice.ModelKey]
		if !ok || len(media.Variants) == 0 || media.CapRevision == "" || media.Connection <= 0 {
			return BadAuthRequest("该级联视频型号未发布受管执行合同")
		}
		managed := false
		for _, variant := range media.Variants {
			managed = managed || variant.GenerationV1 && variant.Kind == "video" && variant.NativeRequest != nil
		}
		if !managed {
			return BadAuthRequest("该级联视频型号没有可用的受管变体")
		}
		profile, err := run.videoProfile(choice)
		if err != nil {
			return err
		}
		if issue := profile.screen(settings.AspectRatio, profile.effectiveResolution(settings.VideoResolution)).Issue; issue != "" {
			return BadAuthRequest(issue)
		}
		if issue := profile.continuityIssue(settings); issue != "" {
			return BadAuthRequest(issue)
		}
		if strings.TrimSpace(segment.VideoPromptOverride) == "" && strings.TrimSpace(segment.VideoPrompt) == "" {
			return BadAuthRequest("级联视频提示词为空")
		}
		var previous *model.DramaSegment
		for i := range rows {
			if rows[i].ID == segment.ID && i > 0 {
				copy := rows[i-1]
				// The selected predecessor will provide a new tail. Validate the
				// same pending-tail contract without using its obsolete thumbnail.
				if selected[copy.ID] {
					copy.TailFrameResourceID = ""
				} else if copy.TailFrameResourceID == "" || copy.VideoStatus != model.DramaMediaReady {
					return BadAuthRequest("级联范围外的前置视频尚未就绪")
				}
				previous = &copy
			}
		}
		found := false
		for _, draft := range drafts {
			if draft.view.Index != segment.SegmentIndex {
				continue
			}
			found = true
			request, _, _, err := preparation.prepare(settings, draft, *segment, previous, casts)
			if err != nil {
				return BadAuthRequest(err.Error())
			}
			if len(request.UnknownReferences) > 0 || segment.PromptSeconds > 0 && segment.PromptSeconds != request.Seconds {
				return BadAuthRequest("级联段的提示词引用或时长需要重新核对")
			}
			if previous != nil {
				role := "first_frame"
				if request.TailFrameAsReference {
					role = "reference_image"
				}
				supported := false
				for _, variant := range media.Variants {
					if !variant.GenerationV1 || variant.Kind != "video" || variant.NativeRequest == nil {
						continue
					}
					for _, slot := range variant.NativeRequest.References {
						if slot.Role == role && (slot.MaxItems == nil || *slot.MaxItems > 0) {
							supported = true
						}
					}
				}
				if !supported {
					return BadAuthRequest("受管视频变体不支持级联所需的首帧")
				}
			}
			if request.PromptMaxChars > 0 && utf8.RuneCountInString(request.submissionPrompt(*segment, map[string]any{})) > request.PromptMaxChars {
				return BadAuthRequest("级联段的提示词超过模型发布上限")
			}
		}
		if !found {
			return BadAuthRequest("级联段没有可生成的镜头")
		}
	}
	return nil
}
