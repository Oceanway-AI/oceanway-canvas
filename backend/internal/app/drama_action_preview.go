package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platformintegration"
	"yingce/backend/internal/repository"
)

type DramaActionTarget struct {
	EpisodeID string `json:"episodeId,omitempty"`
	CastID    string `json:"castId,omitempty"`
	Segments  []int  `json:"segments,omitempty"`
	ShotID    string `json:"shotId,omitempty"`
	ChapterID string `json:"chapterId,omitempty"`
}
type DramaActionSegmentVersion struct {
	ID       string `json:"id"`
	Index    int    `json:"index"`
	Revision int64  `json:"revision"`
}
type DramaActionPreviewInput struct {
	OnlySelected    bool                           `json:"onlySelected"`
	VideoModel      *DramaModelChoice              `json:"videoModel,omitempty"`
	RestyleSegments bool                           `json:"restyleSegments,omitempty"`
	Rewrite         *RewriteDramaEpisodeRequest    `json:"rewrite,omitempty"`
	Adopt           *AdoptDramaSegmentVideoRequest `json:"adopt,omitempty"`
	Release         *DramaReleasePreviewInput      `json:"release,omitempty"`
	Retry           *DramaRetryPreviewInput        `json:"retry,omitempty"`
	RegenerateAll   *RegenerateDramaCastsRequest   `json:"regenerateAll,omitempty"`
	Edit            *DramaSavePreviewInput         `json:"edit,omitempty"`
}
type DramaActionPreviewRequest struct {
	Operation                  string                      `json:"operation"`
	Target                     DramaActionTarget           `json:"target"`
	Input                      DramaActionPreviewInput     `json:"input"`
	ExpectedProductionRevision *int64                      `json:"expectedProductionRevision"`
	ExpectedEpisodeRevision    *int64                      `json:"expectedEpisodeRevision,omitempty"`
	ExpectedRevision           *int64                      `json:"expectedRevision,omitempty"`
	ExpectedSegments           []DramaActionSegmentVersion `json:"expectedSegments,omitempty"`
	DispatchPolicy             string                      `json:"dispatchPolicy"`
}
type ExecuteDramaActionRequest struct {
	DramaActionPreviewRequest
	CommandID string `json:"commandId"`
	PreviewID string `json:"previewId"`
}
type DramaActionDependency struct {
	ObjectID string `json:"objectId"`
	Reason   string `json:"reason"`
	Message  string `json:"message"`
}
type DramaActionPreview struct {
	PreviewID      string                  `json:"previewId,omitempty"`
	ExpiresAt      string                  `json:"expiresAt,omitempty"`
	Allowed        bool                    `json:"allowed"`
	Operation      string                  `json:"operation"`
	DispatchPolicy string                  `json:"dispatchPolicy"`
	Scope          map[string]any          `json:"scope"`
	Dependencies   []DramaActionDependency `json:"dependencies"`
	Effects        map[string]any          `json:"effects"`
	Pricing        struct {
		State        string  `json:"state"`
		Kind         string  `json:"kind"`
		QuotedPoints *string `json:"quotedPoints,omitempty"`
		IncludesText bool    `json:"includesText"`
	} `json:"pricing"`
	Budget            platformclient.RunBudgetBalance `json:"budget"`
	CanAdmitAllAtOnce bool                            `json:"canAdmitAllAtOnce"`
	Warnings          []DramaActionDependency         `json:"warnings"`
}
type dramaPreviewMediaBinding struct {
	Model              string `json:"model"`
	VariantID          string `json:"variantId"`
	BodyHash           string `json:"bodyHash"`
	PriceVersion       string `json:"priceVersion"`
	CapabilityRevision string `json:"capabilityRevision"`
	ConnectionRevision int64  `json:"connectionRevision"`
	QuotedPoints       string `json:"quotedPoints"`
}
type dramaActionPreviewToken struct {
	Version      int    `json:"version"`
	Owner        string `json:"owner"`
	Product      string `json:"product"`
	Workspace    string `json:"workspace"`
	ProjectID    string `json:"projectId"`
	BudgetID     string `json:"budgetId"`
	IntentHash   string `json:"intentHash"`
	SnapshotHash string `json:"snapshotHash"`
	Expires      int64  `json:"expires"`
}

// A price book belongs to one authorized preview or one release validation.
// It is never shared by requests and is not included in a preview receipt.
type dramaQuoteKey struct {
	model, variant, protocol, price, capability string
	connection                                  int64
	parameters                                  [sha256.Size]byte
}

type dramaActionPrepared struct {
	prices      map[dramaQuoteKey]platformclient.MediaPriceEstimate
	View        DramaActionPreview
	Token       dramaActionPreviewToken
	Run         *dramaRun
	Episode     *model.DramaEpisode
	Cast        *model.DramaCast
	Segments    []model.DramaSegment
	Bindings    map[string]dramaPreviewMediaBinding
	Checks      []repository.DramaRevisionCheck
	PlannedJobs []model.DramaJob
	SourceHash  string
	// A segment model change is read-only until the exact preview is accepted.
	modelEnvelope string
}

func dramaPreviewStale() error {
	err := NewAppError(http.StatusConflict, "当前内容或生成条件已更新，请重试")
	err.Reason = "drama_preview_stale"
	return err
}

func dramaPreviewHash(value any) string {
	encoded, _ := json.Marshal(value)
	return fmt.Sprintf("%x", sha256.Sum256(encoded))
}

func dramaPreviewCastsHash(casts []model.DramaCast) string {
	ordered := slices.Clone(casts)
	slices.SortFunc(ordered, func(a, b model.DramaCast) int { return strings.Compare(a.ID, b.ID) })
	return dramaPreviewHash(ordered)
}

func dramaPreviewReferencedCasts(casts []model.DramaCast, target *model.DramaCast) []model.DramaCast {
	if target == nil {
		return casts
	}
	return slices.DeleteFunc(slices.Clone(casts), func(c model.DramaCast) bool {
		return c.ID != target.ID && c.ID != target.ParentID
	})
}

func validateDramaPreviewDispatch(job *model.DramaJob, selected platformintegration.ModelSelection, body []byte, media studioDramaMediaModel) error {
	var payload dramaRevisionPayload
	if job.PayloadJSON == "" {
		return nil
	}
	if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
		return err
	}
	bound := payload.PreviewBinding
	if bound == nil {
		return nil
	}
	if bound.Model != selected.Name || bound.VariantID != selected.ID || bound.BodyHash != fmt.Sprintf("%x", sha256.Sum256(body)) || bound.PriceVersion != selected.Price.Version || bound.CapabilityRevision != media.CapRevision || bound.ConnectionRevision != media.Connection {
		return dramaPreviewStale()
	}
	return nil
}

// PreviewStudioDramaAction is read-only: current identity, original pool and exact native media quotes.
func (s *Service) PreviewStudioDramaAction(ctx context.Context, session platformclient.SessionContext, owner, projectID string, req DramaActionPreviewRequest) (DramaActionPreview, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	scope, err := s.studioDramaCommandScope(ctx, session, owner)
	if err != nil {
		return DramaActionPreview{}, err
	}
	started := time.Now()
	prepared, err := s.prepareStudioDramaAction(ctx, session, scope, projectID, req)
	if err != nil {
		return DramaActionPreview{}, err
	}
	if prepared.View.Allowed {
		token, err := s.encryptStudioValue(prepared.Token)
		if err != nil {
			return DramaActionPreview{}, err
		}
		prepared.View.PreviewID, prepared.View.ExpiresAt = token, time.Unix(prepared.Token.Expires, 0).UTC().Format(time.RFC3339)
	}
	s.rememberDramaQuote(owner, projectID, req, prepared, started)
	return prepared.View, nil
}

func (s *Service) prepareStudioDramaAction(ctx context.Context, session platformclient.SessionContext, scope dramaCommandScope, projectID string, req DramaActionPreviewRequest) (*dramaActionPrepared, error) {
	if strings.HasSuffix(req.Operation, ".edit") {
		return s.prepareStudioDramaSavePreview(scope, projectID, req)
	}
	if req.Input.Release != nil && req.Operation != "media.release" || req.Input.RegenerateAll != nil && req.Operation != "cast.regenerate_all" || req.Input.Rewrite != nil && req.Operation != "episode.rewrite" || req.Input.Adopt != nil && req.Operation != "segment.adopt" {
		return nil, BadAuthRequest("预检操作与输入类型不一致")
	}
	if req.Operation == "cast.regenerate_all" {
		return s.prepareStudioDramaCastBatchPreview(ctx, session, scope, projectID, req)
	}
	if req.Operation == "media.release" {
		return s.prepareStudioDramaReleasePreview(ctx, session, scope, projectID, req)
	}
	if req.Operation == "retry_failed" {
		return s.prepareStudioDramaRetryPreview(ctx, session, scope, projectID, req)
	}
	if req.Operation == "segment.adopt" {
		return s.prepareStudioDramaAdoptionPreview(ctx, scope, projectID, req)
	}
	if req.Operation == "segment.prompts" || req.Operation == "episode.rewrite" {
		return s.prepareStudioDramaTextPreview(ctx, scope, projectID, req)
	}
	if req.Operation != "segment.generate" && req.Operation != "cast.regenerate" {
		err := NewAppError(422, "此操作尚未支持受管预检")
		err.Reason = "drama_action_preview_unavailable"
		return nil, err
	}
	if req.Input.Rewrite != nil || req.Input.Adopt != nil || req.Input.Retry != nil {
		return nil, BadAuthRequest("媒体预检不接受其他操作的输入")
	}
	if req.DispatchPolicy != DramaDispatchSelectedOnly {
		return nil, NewAppError(422, "本批预检仅支持明确选中的对象")
	}
	if req.ExpectedProductionRevision == nil {
		err := NewAppError(428, "请提供作品读取版本")
		err.Reason = "drama_precondition_required"
		return nil, err
	}
	project, row, err := s.dramaForUser(scope.Owner, projectID)
	if err != nil {
		return nil, err
	}
	if err := checkDramaReadRevision(projectID, "production", projectID, req.ExpectedProductionRevision, row.Revision); err != nil {
		return nil, err
	}
	if row.Status == model.DramaStatusDraft {
		return nil, BadAuthRequest("请先开始制作并确认整剧预算")
	}
	authority, err := s.readStudioDramaAuthority(scope.Owner, projectID)
	if err != nil {
		return nil, err
	}
	if authority.Payer != scope.Owner || authority.Workspace != scope.Workspace || authority.Product != "" && authority.Product != scope.Product || authority.BudgetID == "" || authority.Expires <= time.Now().Unix() {
		return nil, Forbidden("原作品预算授权与当前身份或空间不符")
	}
	if !s.StudioDramaRunBudgetEnabled() {
		return nil, NewAppError(503, "整剧预算制作尚未开放")
	}
	run := &dramaRun{s: s, project: project, production: row, settings: parseDramaSettings(row.SettingsJSON), meta: parseDramaBibleMeta(row.BibleJSON), platformRun: authority}
	if err := run.loadCasts(); err != nil {
		return nil, err
	}
	p := &dramaActionPrepared{Run: run, Bindings: map[string]dramaPreviewMediaBinding{}, View: DramaActionPreview{Operation: req.Operation, DispatchPolicy: req.DispatchPolicy, Dependencies: []DramaActionDependency{}, Warnings: []DramaActionDependency{}, Effects: map[string]any{"resumesProject": false, "queuesDependentAssets": []string{}}}}
	p.Checks = []repository.DramaRevisionCheck{{Kind: "production", ID: projectID, Expected: req.ExpectedProductionRevision}}
	if row.Status == model.DramaStatusRunning {
		p.View.Warnings = append(p.View.Warnings, DramaActionDependency{Reason: "project_still_running", Message: "全剧仍在运行，本次只新增所选对象"})
	}
	if req.Operation == "cast.regenerate" {
		if req.ExpectedRevision == nil || req.Target.CastID == "" || req.Target.EpisodeID != "" || len(req.Target.Segments) > 0 || req.Input.VideoModel != nil {
			return nil, BadAuthRequest("请提供当前资产及读取版本")
		}
		p.Cast, err = s.repo.DramaCast(projectID, req.Target.CastID)
		if err != nil {
			return nil, err
		}
		if err := checkDramaReadRevision(projectID, "cast", p.Cast.ID, req.ExpectedRevision, p.Cast.Revision); err != nil {
			return nil, err
		}
		p.Checks = append(p.Checks, repository.DramaRevisionCheck{Kind: "cast", ID: p.Cast.ID, Expected: req.ExpectedRevision})
		p.View.Scope = map[string]any{"kind": "cast", "castIds": []string{p.Cast.ID}}
		p.View.Effects["replacesCurrent"] = p.Cast.ImageResourceID != ""
		marks := []map[string]any{}
		if req.Input.RestyleSegments {
			shots, e := s.repo.DramaShotsReferencingCast(projectID, p.Cast.ID)
			if e != nil {
				return nil, e
			}
			seen := map[string]bool{}
			for _, shot := range shots {
				key := shot.EpisodeID + ":" + itoa(shot.SegmentIndex)
				if seen[key] {
					continue
				}
				seen[key] = true
				segments, e := s.repo.DramaSegments(shot.EpisodeID)
				if e != nil {
					return nil, e
				}
				for _, segment := range segments {
					if segment.SegmentIndex == shot.SegmentIndex {
						revision := segment.Revision
						p.Checks = append(p.Checks, repository.DramaRevisionCheck{Kind: "segment", ID: segment.ID, Expected: &revision})
						marks = append(marks, map[string]any{"episodeId": shot.EpisodeID, "segmentId": segment.ID, "index": segment.SegmentIndex, "revision": segment.Revision})
					}
				}
			}
		}
		p.View.Effects["marksStale"] = marks
		if p.Cast.Locked || mediaBusyStatus(p.Cast.ImageStatus) {
			p.addDependency(p.Cast.ID, "cast_busy_or_locked", "资产已锁定或正在生成")
		} else if !dramaCastHasImageBrief(*p.Cast) {
			p.addDependency(p.Cast.ID, "cast_description_missing", "请先填写资产外观")
		} else {
			input, waiting, e := run.castImageTask(&model.DramaJob{ProjectID: projectID, CastID: p.Cast.ID}, p.Cast)
			if e != nil {
				p.addDependency(p.Cast.ID, "media_unavailable", e.Error())
			} else if waiting {
				p.addDependency(p.Cast.ID, "base_image_pending", "角色基础图尚未就绪")
			} else if err := p.quote(ctx, session, p.Cast.ID, input); err != nil {
				return nil, err
			}
		}
	} else {
		if req.Target.EpisodeID == "" || req.Target.CastID != "" || req.ExpectedEpisodeRevision == nil || !req.Input.OnlySelected || req.Input.RestyleSegments {
			return nil, BadAuthRequest("请提供当前集和仅所选段的读取版本")
		}
		p.Episode, err = s.repo.DramaEpisode(projectID, req.Target.EpisodeID)
		if err != nil {
			return nil, err
		}
		if err := checkDramaReadRevision(projectID, "episode", p.Episode.ID, req.ExpectedEpisodeRevision, p.Episode.Revision); err != nil {
			return nil, err
		}
		p.Checks = append(p.Checks, repository.DramaRevisionCheck{Kind: "episode", ID: p.Episode.ID, Expected: req.ExpectedEpisodeRevision})
		indexes, e := (GenerateDramaSegmentsRequest{Segments: req.Target.Segments}).segmentIndexes()
		if e != nil {
			return nil, e
		}
		if len(indexes) != len(req.Target.Segments) {
			return nil, BadAuthRequest("所选片段不可重复")
		}
		if len(indexes) != len(req.ExpectedSegments) {
			return nil, BadAuthRequest("所选段与读取版本不一致")
		}
		rows, e := s.repo.DramaSegments(p.Episode.ID)
		if e != nil {
			return nil, e
		}
		shots, e := s.repo.DramaShots(p.Episode.ID)
		if e != nil {
			return nil, e
		}
		assetState, e := loadDramaEpisodeAssets(s.repo, projectID, p.Episode.ID)
		if e != nil {
			return nil, e
		}
		p.View.Effects["assetReadiness"] = assetState
		if !assetState.Ready {
			p.addDependency(p.Episode.ID, dramaEpisodeAssetsNotReady, assetState.message())
		}
		if choice := req.Input.VideoModel; assetState.Ready && choice != nil && !choice.Empty() {
			if choice.ChannelID != StudioPlatformChannelID || choice.LogicalModelID != "" {
				return nil, BadAuthRequest("请选择当前平台视频模型")
			}
			if _, exists := authority.Media[choice.ModelKey]; !exists {
				root, expanded, changed, err := s.readStudioDramaModelExpansion(scope.Owner, projectID, map[string][]DramaModelChoice{"video": {*choice}})
				if err != nil {
					return nil, err
				}
				if expanded.grant != authority.grant || expanded.BudgetID != authority.BudgetID || expanded.Payer != authority.Payer ||
					expanded.Workspace != authority.Workspace || expanded.Product != authority.Product || expanded.StartID != authority.StartID || expanded.Expires <= time.Now().Unix() {
					return nil, dramaPreviewStale()
				}
				run.platformRun = expanded
				if changed {
					p.modelEnvelope = root.EnvelopeEncrypted
				}
			}
		}
		casts := map[string]model.DramaCast{}
		for _, cast := range run.casts {
			casts[cast.ID] = cast
		}
		selectedIDs := []string{}
		for _, index := range indexes {
			position := slices.IndexFunc(rows, func(row model.DramaSegment) bool { return row.SegmentIndex == index })
			if position < 0 {
				return nil, BadAuthRequest("剧情段不存在")
			}
			segment := rows[position]
			versionIndex := slices.IndexFunc(req.ExpectedSegments, func(v DramaActionSegmentVersion) bool { return v.Index == index })
			if versionIndex < 0 {
				return nil, BadAuthRequest("缺少所选段读取版本")
			}
			version := req.ExpectedSegments[versionIndex]
			if version.ID != segment.ID || version.Revision != segment.Revision {
				return nil, dramaPreviewStale()
			}
			p.Checks = append(p.Checks, repository.DramaRevisionCheck{Kind: "segment", ID: segment.ID, Expected: &version.Revision})
			selectedIDs = append(selectedIDs, segment.ID)
			p.Segments = append(p.Segments, segment)
			if !assetState.Ready {
				continue
			}
			if req.Input.VideoModel != nil {
				if req.Input.VideoModel.Empty() {
					segment.VideoModelJSON = ""
				} else {
					b, _ := json.Marshal(req.Input.VideoModel)
					segment.VideoModelJSON = string(b)
				}
			}
			if !dramaPromptReady(segment) || mediaBusyStatus(segment.VideoStatus) {
				p.addDependency(segment.ID, "segment_not_ready", "段提示词未就绪或视频正在生成")
				continue
			}
			var previous *model.DramaSegment
			if position > 0 && dramaSegmentNeedsTail(run.settings, shots, index) {
				previous = &rows[position-1]
				priorVersion := previous.Revision
				p.Checks = append(p.Checks, repository.DramaRevisionCheck{Kind: "segment", ID: previous.ID, Expected: &priorVersion})
			}
			found := false
			for _, draft := range buildDramaSegmentDrafts(run.settings, run.meta, shots, casts, rows) {
				if draft.view.Index != index {
					continue
				}
				found = true
				preparation := dramaSegmentPreparation{videoProfile: run.videoProfile, resource: s.repo.Resource, speakerIndex: dramaSpeakerIndex(casts)}
				request, refs, audios, e := preparation.prepare(run.settings, draft, segment, previous, casts)
				if req.Input.VideoModel != nil && len(req.ExpectedSegments) == 1 && len(request.References) == len(draft.view.Request.References) && request.Operation != "" {
					p.View.Effects["referencePlan"] = request.referencePlan()
				}
				if e != nil {
					p.addDependency(segment.ID, "media_unavailable", e.Error())
					break
				}
				if request.FirstFramePending {
					p.addDependency(segment.ID, "previous_tail_pending", "上一段尾帧尚未就绪")
					break
				}
				if len(request.UnknownReferences) > 0 || segment.PromptSeconds > 0 && segment.PromptSeconds != request.Seconds {
					p.addDependency(segment.ID, "prompt_needs_review", "请先核对提示词引用与时长")
					break
				}
				input, e := run.segmentMediaTask(&model.DramaJob{ProjectID: projectID, EpisodeID: p.Episode.ID, ShotID: segment.ID}, segment, request, refs, audios)
				if e != nil {
					return nil, e
				}
				if request.PromptMaxChars > 0 && utf8.RuneCountInString(input.Prompt) > request.PromptMaxChars {
					p.addDependency(segment.ID, "prompt_too_long", "提示词需精简后重新预检")
					break
				}
				if e = p.quote(ctx, session, segment.ID, input); e != nil {
					return nil, e
				}
				break
			}
			if !found {
				p.addDependency(segment.ID, "shots_missing", "剧情段缺少分镜")
			}
		}
		p.View.Scope = map[string]any{"kind": "segments", "episodeId": p.Episode.ID, "segmentIds": selectedIDs}
		p.View.Effects["replacesCurrent"] = slices.ContainsFunc(p.Segments, func(row model.DramaSegment) bool { return row.VideoResourceID != "" })
		p.View.Effects["preservesCurrentUntilReady"] = true
	}
	// Dependencies used in native requests may change independently of the selected object.
	for _, c := range dramaPreviewReferencedCasts(run.casts, p.Cast) {
		p.Checks = append(p.Checks, repository.DramaRevisionCheck{Kind: "cast", ID: c.ID, Expected: &c.Revision})
	}
	slices.SortFunc(p.Checks, func(a, b repository.DramaRevisionCheck) int {
		if c := strings.Compare(a.Kind, b.Kind); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	p.View.Budget, err = s.StudioDramaBudget(ctx, scope.Owner, projectID)
	if err != nil {
		return nil, err
	}
	p.View.Pricing.Kind = "quoted_media"
	amount := new(big.Rat)
	for _, binding := range p.Bindings {
		value, _ := new(big.Rat).SetString(binding.QuotedPoints)
		amount.Add(amount, value)
	}
	if len(p.Bindings) > 0 {
		text := strings.TrimRight(strings.TrimRight(amount.FloatString(18), "0"), ".")
		if text == "" {
			text = "0"
		}
		p.View.Pricing.QuotedPoints = &text
	}
	p.View.Pricing.State = "unavailable"
	if len(p.Bindings) > 0 {
		p.View.Pricing.State = "partial"
	}
	p.View.Allowed = len(p.View.Dependencies) == 0 && len(p.Bindings) > 0
	if p.View.Allowed {
		p.View.Pricing.State = "available"
	}
	remaining, valid := new(big.Rat).SetString(p.View.Budget.RemainingPoints)
	p.View.CanAdmitAllAtOnce = p.View.Allowed && valid && remaining.Cmp(amount) >= 0
	if p.View.Allowed && !p.View.CanAdmitAllAtOnce {
		p.View.Warnings = append(p.View.Warnings, DramaActionDependency{Reason: "budget_insufficient_for_batch", Message: "当前余量不足以同时受理全部所选对象"})
	}
	p.Token = dramaActionPreviewToken{Version: 1, Owner: scope.Owner, Product: scope.Product, Workspace: scope.Workspace, ProjectID: projectID, BudgetID: authority.BudgetID, IntentHash: dramaPreviewHash(req), SnapshotHash: dramaPreviewHash(struct {
		Bindings map[string]dramaPreviewMediaBinding
		Checks   []repository.DramaRevisionCheck
		Settings string
		Status   string
	}{p.Bindings, p.Checks, row.SettingsJSON, row.Status}), Expires: time.Now().Add(5 * time.Minute).Unix()}
	return p, nil
}

func (p *dramaActionPrepared) addDependency(id, reason, message string) {
	p.View.Dependencies = append(p.View.Dependencies, DramaActionDependency{ObjectID: id, Reason: reason, Message: message})
}

// Platform replaces the prompt before metering OpenAI image generation.
// Keep every other native field (including unknown/new ones) in the price key.
// The execution binding below always hashes the original, unmodified body.
func dramaPriceInput(protocol string, in platformclient.MediaPriceEstimateRequest) dramaQuoteKey {
	body := in.NativeRequest
	if protocol == "openai.image.generate" {
		var fields map[string]json.RawMessage
		if json.Unmarshal(body, &fields) == nil && fields["prompt"] != nil {
			delete(fields, "prompt")
			if normalized, err := json.Marshal(fields); err == nil {
				body = normalized
			}
		}
	}
	return dramaQuoteKey{model: in.Model, variant: in.VariantID, protocol: protocol, price: in.ExpectedPriceVersion, capability: in.ExpectedCapabilityRevision, connection: in.ExpectedConnectionRevision, parameters: sha256.Sum256(body)}
}

// Deduplicate successful reads only for this preflight. Failures never authorize execution.
func (p *dramaActionPrepared) readPrice(ctx context.Context, session platformclient.SessionContext, protocol string, in platformclient.MediaPriceEstimateRequest) (platformclient.MediaPriceEstimate, error) {
	key := dramaPriceInput(protocol, in)
	if q, ok := p.prices[key]; ok {
		return q, nil
	}
	client := p.Run.s.studioGateway(ctx).Client
	result, err := client.EstimateMediaPrice(ctx, session, in)
	if err == nil {
		if p.prices == nil {
			p.prices = make(map[dramaQuoteKey]platformclient.MediaPriceEstimate)
		}
		p.prices[key] = result.Data
	}
	return result.Data, err
}

func (p *dramaActionPrepared) quote(ctx context.Context, session platformclient.SessionContext, id string, input CreateTaskRequest) error {
	ctx = p.Run.s.domainContext(ctx, "drama")
	media, ok := p.Run.platformRun.Media[input.Model]
	if !ok {
		p.addDependency(id, "model_not_in_budget", "型号尚未纳入原作品预算授权")
		return nil
	}
	selected, body, err := p.Run.s.compileStudioDramaMedia(ctx, p.Run.project.UserID, input, media)
	if err != nil {
		p.addDependency(id, "media_unavailable", err.Error())
		return nil
	}
	if selected.NativeRequest == nil {
		p.addDependency(id, "native_contract_required", "此提供方尚未支持稳定素材引用的预检")
		return nil
	}
	q, err := p.readPrice(ctx, session, selected.NativeRequest.Protocol, platformclient.MediaPriceEstimateRequest{Model: selected.Name, VariantID: selected.ID, NativeRequest: body, ExpectedPriceVersion: selected.Price.Version, ExpectedCapabilityRevision: media.CapRevision, ExpectedConnectionRevision: media.Connection})
	if err != nil {
		mapped := studioCatalogError(err)
		var appErr *AppError
		if errors.As(mapped, &appErr) && appErr.Status == 409 {
			return dramaPreviewStale()
		}
		return mapped
	}
	if q.Model != selected.Name || q.ModelType != selected.Kind || q.VariantID != selected.ID || q.PriceVersion != selected.Price.Version || q.CapabilityRevision != media.CapRevision || q.ConnectionRevision != media.Connection {
		return dramaPreviewStale()
	}
	if q.State != "available" || q.Points == nil || !studioValidDecimal(*q.Points) {
		p.addDependency(id, "quote_unavailable", "当前完整请求暂无有效服务端报价")
		return nil
	}
	value, ok := new(big.Rat).SetString(*q.Points)
	if !ok || value.Sign() < 0 {
		return NewAppError(502, "平台返回无效报价")
	}
	if dot := strings.IndexByte(*q.Points, '.'); dot >= 0 && len(strings.TrimRight((*q.Points)[dot+1:], "0")) > 18 {
		return NewAppError(502, "平台报价精度超出展示合同")
	}
	p.Bindings[id] = dramaPreviewMediaBinding{Model: selected.Name, VariantID: selected.ID, BodyHash: fmt.Sprintf("%x", sha256.Sum256(body)), PriceVersion: selected.Price.Version, CapabilityRevision: media.CapRevision, ConnectionRevision: media.Connection, QuotedPoints: *q.Points}
	return nil
}

func (s *Service) ExecutePreviewedDramaAction(ctx context.Context, session platformclient.SessionContext, owner, projectID string, req ExecuteDramaActionRequest) (out DramaCommandReceipt, failure error) {
	if strings.HasSuffix(req.Operation, ".edit") {
		return DramaCommandReceipt{}, NewAppError(422, "保存请使用原编辑接口并携带影响预览回执")
	}
	if req.Operation == "cast.regenerate_all" {
		if req.Input.RegenerateAll == nil {
			return DramaCommandReceipt{}, BadAuthRequest("缺少资产重做范围")
		}
		return s.RegenerateStudioDramaCastsCommand(ctx, session, owner, projectID, RegenerateDramaCastsCommandRequest{RegenerateDramaCastsRequest: *req.Input.RegenerateAll, CommandID: req.CommandID, PreviewID: req.PreviewID, ExpectedProductionRevision: req.ExpectedProductionRevision})
	}
	if req.Operation == "media.release" {
		if req.Input.Release == nil {
			return DramaCommandReceipt{}, BadAuthRequest("缺少媒体放行范围")
		}
		return s.ReleaseStudioDramaMediaCommand(ctx, session, owner, projectID, ReleaseDramaMediaCommandRequest{ReleaseDramaMediaRequest: req.Input.Release.ReleaseDramaMediaRequest, ExpectedEpisodes: req.Input.Release.ExpectedEpisodes, CommandID: req.CommandID, PreviewID: req.PreviewID, ExpectedProductionRevision: req.ExpectedProductionRevision, DispatchPolicy: req.DispatchPolicy})
	}
	if req.Operation == "retry_failed" {
		if req.Input.Retry == nil {
			return out, BadAuthRequest("缺少失败重试范围")
		}
		input := RetryFailedDramaCommandRequest{CommandID: req.CommandID, PreviewID: req.PreviewID, ExpectedProductionRevision: req.ExpectedProductionRevision, Scope: req.Input.Retry.Scope, DispatchPolicy: req.DispatchPolicy}
		if dramaPreviewHash(req.DramaActionPreviewRequest) != dramaPreviewHash(retryCommandPreviewRequest(input)) {
			return out, BadAuthRequest("失败重试不接受其他操作参数")
		}
		return s.RetryFailedStudioDramaCommand(ctx, session, owner, projectID, input)
	}
	if req.Operation == "segment.adopt" {
		return DramaCommandReceipt{}, NewAppError(422, "视频采用请使用原片段视频接口并携带预检回执")
	}
	if req.Operation == "segment.prompts" {
		accepted, err := s.RequestStudioDramaSegmentPromptsCommand(ctx, session, owner, projectID, req.Target.EpisodeID, DramaSegmentPromptsCommandRequest{CommandID: req.CommandID, PreviewID: req.PreviewID, ExpectedProductionRevision: req.ExpectedProductionRevision, ExpectedEpisodeRevision: req.ExpectedEpisodeRevision, Segments: req.Target.Segments, ExpectedSegments: req.ExpectedSegments, DispatchPolicy: req.DispatchPolicy})
		return accepted.Command, err
	}
	if req.Operation == "episode.rewrite" {
		if req.Input.Rewrite == nil {
			return DramaCommandReceipt{}, BadAuthRequest("缺少本集重写设置")
		}
		accepted, err := s.RewriteStudioDramaEpisodeCommand(ctx, session, owner, projectID, req.Target.EpisodeID, DramaEpisodeRewriteCommandRequest{RewriteDramaEpisodeRequest: *req.Input.Rewrite, CommandID: req.CommandID, PreviewID: req.PreviewID, ExpectedProductionRevision: req.ExpectedProductionRevision, DispatchPolicy: req.DispatchPolicy})
		return accepted.Command, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	scope, err := s.studioDramaCommandScope(ctx, session, owner)
	if err != nil {
		return DramaCommandReceipt{}, err
	}
	if _, _, err = s.dramaForUser(owner, projectID); err != nil {
		return DramaCommandReceipt{}, err
	}
	intent, err := newDramaCommandIntent(scope, req.CommandID, req.Operation, projectID, req)
	if err != nil {
		return DramaCommandReceipt{}, err
	}
	intent.ProjectID = projectID
	enteredApply := false
	defer func() {
		if failure == nil || enteredApply {
			return
		}
		row, replayed, err := s.settleDramaCommandRejection(ctx, intent, failure)
		if err != nil {
			failure = err
			return
		}
		if err = readDramaCommandRejection(row); err != nil {
			failure = err
			return
		}
		out, failure = dramaCommandView(row, replayed), nil
	}()
	if existing, e := s.repo.DramaCommand(owner, scope.Product, req.CommandID); e == nil {
		if existing.IntentHash != intent.IntentHash || existing.WorkspaceID != scope.Workspace {
			enteredApply = true
			return DramaCommandReceipt{}, dramaCommandError(repository.ErrDramaCommandIntentConflict)
		}
		if existing.State == model.DramaCommandAccepted || existing.State == model.DramaCommandApplied || existing.State == model.DramaCommandRejected {
			enteredApply = true
			if err := readDramaCommandRejection(existing); err != nil {
				return DramaCommandReceipt{}, err
			}
			return dramaCommandView(existing, true), nil
		}
	} else if !errors.Is(e, gorm.ErrRecordNotFound) {
		return DramaCommandReceipt{}, e
	}
	var frozen dramaActionPreviewToken
	if len(req.PreviewID) > 32768 || s.decryptStudioValue(req.PreviewID, &frozen) != nil || frozen.Version != 1 || frozen.Expires < time.Now().Unix() || frozen.Owner != owner || frozen.Product != scope.Product || frozen.Workspace != scope.Workspace || frozen.ProjectID != projectID || frozen.IntentHash != dramaPreviewHash(req.DramaActionPreviewRequest) {
		return DramaCommandReceipt{}, dramaPreviewStale()
	}
	p, err := s.prepareStudioDramaAction(ctx, session, scope, projectID, req.DramaActionPreviewRequest)
	if err != nil {
		return DramaCommandReceipt{}, err
	}
	if !p.View.Allowed || p.Token.SnapshotHash != frozen.SnapshotHash || p.Token.BudgetID != frozen.BudgetID {
		return DramaCommandReceipt{}, dramaPreviewStale()
	}
	enteredApply = true
	var callbackFailure error
	row, replayed, err := s.repo.WithContext(ctx).ApplyDramaCommand(intent, func(repo *repository.Repository) (outcome repository.DramaCommandOutcome, callbackErr error) {
		defer func() { callbackFailure = callbackErr }()
		if err := repo.LockStudioDramaBudget(owner, projectID); err != nil {
			if errors.Is(err, repository.ErrTaskStateConflict) {
				return repository.DramaCommandOutcome{}, Forbidden("原作品预算授权已结束")
			}
			return repository.DramaCommandOutcome{}, err
		}
		var jobs []model.DramaJob
		err := repo.WithDramaEditRevisions(projectID, p.Checks, func(tx *repository.Repository) error {
			now := time.Now()
			fresh, err := tx.DramaProduction(projectID)
			if err != nil {
				return err
			}
			root, err := tx.StudioExecution(owner, projectID)
			if err != nil {
				return err
			}
			var authority studioDramaAuthority
			if s.decryptStudioValue(root.EnvelopeEncrypted, &authority) != nil || authority.Expires <= now.Unix() || authority.BudgetID != frozen.BudgetID || authority.Workspace != scope.Workspace {
				return Forbidden("原作品预算授权已失效")
			}
			if fresh.Status == model.DramaStatusDraft {
				return BadAuthRequest("请先开始制作")
			}
			if fresh.PauseReason == "run_budget_exhausted" {
				return dramaRunBudgetExhaustedError()
			}
			if p.modelEnvelope != "" {
				if root.EnvelopeEncrypted != p.modelEnvelope || root.AuthorizationEncrypted != p.Run.platformRun.grant {
					return dramaPreviewStale()
				}
				encoded, err := s.encryptStudioValue(p.Run.platformRun)
				if err != nil {
					return err
				}
				if err = tx.RefreshStudioDramaCapabilities(owner, projectID, p.modelEnvelope, encoded); err != nil {
					return err
				}
			}
			currentCasts, err := tx.DramaCasts(projectID)
			if err != nil {
				return err
			}
			if dramaPreviewCastsHash(dramaPreviewReferencedCasts(currentCasts, p.Cast)) != dramaPreviewCastsHash(dramaPreviewReferencedCasts(p.Run.casts, p.Cast)) {
				return dramaPreviewStale()
			}
			inactive := dramaScopedInactive(fresh.Status, DramaDispatchSelectedOnly)
			if p.Cast != nil {
				current, err := tx.DramaCast(projectID, p.Cast.ID)
				if err != nil {
					return err
				}
				if current.Locked || mediaBusyStatus(current.ImageStatus) {
					return dramaPreviewStale()
				}
				if current.ParentID != "" {
					parent, e := tx.DramaCast(projectID, current.ParentID)
					if e != nil {
						return e
					}
					if parent.ImageStatus != model.DramaMediaReady || parent.ImageResourceID == "" {
						return dramaPreviewStale()
					}
				}
				if err := tx.UpdateDramaCastFields(p.Cast.ID, map[string]any{"image_status": model.DramaMediaQueued}); err != nil {
					return err
				}
				if req.Input.RestyleSegments {
					if _, err := restyleDramaCastSegments(tx, projectID, p.Cast.ID); err != nil {
						return err
					}
				}
				binding := p.Bindings[p.Cast.ID]
				payload, _ := json.Marshal(dramaRevisionPayload{Revision: p.Cast.Revision + 1, PreviewBinding: &binding})
				jobs = append(jobs, model.DramaJob{ID: newID(), ProjectID: projectID, CastID: p.Cast.ID, Kind: model.DramaJobCastImage, Status: model.DramaJobQueued, RunWhilePaused: inactive, PayloadJSON: string(payload), Priority: castImagePriority(p.Cast.Position), Label: truncateRunes("参考图："+p.Cast.Name, 200), CreatedAt: now, UpdatedAt: now})
			} else {
				currentEpisode, err := tx.DramaEpisode(projectID, p.Episode.ID)
				if err != nil {
					return err
				}
				if currentEpisode.Stage != p.Episode.Stage {
					return dramaPreviewStale()
				}
				for _, selected := range p.Segments {
					current, err := tx.DramaSegment(projectID, selected.ID)
					if err != nil {
						return err
					}
					if !dramaPromptReady(*current) || mediaBusyStatus(current.VideoStatus) {
						return dramaPreviewStale()
					}
				}
				var modelJSON *string
				if req.Input.VideoModel != nil {
					encoded := ""
					if !req.Input.VideoModel.Empty() {
						b, _ := json.Marshal(req.Input.VideoModel)
						encoded = string(b)
					}
					modelJSON = &encoded
				}
				if err := requireDramaEpisodeAssets(tx, projectID, p.Episode.ID); err != nil {
					return err
				}
				segments, err := tx.RequestDramaSegmentWork(projectID, p.Episode.ID, req.Target.Segments, model.DramaJobSegmentVideo, modelJSON)
				if err != nil {
					return err
				}
				for _, segment := range segments {
					binding := p.Bindings[segment.ID]
					previous := dramaPreviousSegmentWork{Status: segment.VideoStatus, Error: segment.VideoError}
					if modelJSON != nil {
						previous.VideoModelJSON = &segment.VideoModelJSON
					}
					payload, _ := json.Marshal(dramaRevisionPayload{Revision: segment.Revision + 1, PreviousWork: &previous, PreviewBinding: &binding})
					jobs = append(jobs, model.DramaJob{ID: newID(), ProjectID: projectID, EpisodeID: p.Episode.ID, ShotID: segment.ID, Kind: model.DramaJobSegmentVideo, Status: model.DramaJobQueued, RunWhilePaused: inactive, PayloadJSON: string(payload), Priority: segmentPriority(dramaRankVideo, p.Episode.Number, segment.SegmentIndex), Label: fmt.Sprintf("第 %d 集 第 %d 段视频", p.Episode.Number, segment.SegmentIndex+1), CreatedAt: now, UpdatedAt: now})
				}
			}
			if err := tx.CreateDramaJobs(jobs); err != nil {
				return err
			}
			if fresh.Status == model.DramaStatusCompleted {
				return tx.UpdateDramaProduction(projectID, map[string]any{"status": model.DramaStatusWaiting, "stage": model.DramaStageProduce, "pause_reason": dramaLocalEditPauseReason})
			}
			return nil
		})
		if err != nil {
			return repository.DramaCommandOutcome{}, dramaEditRevisionError(projectID, err)
		}
		accepted := make([]map[string]string, 0, len(jobs))
		for _, job := range jobs {
			accepted = append(accepted, map[string]string{"jobId": job.ID, "objectId": firstNonEmpty(job.ShotID, job.CastID)})
		}
		result, _ := json.Marshal(map[string]any{"accepted": accepted, "dispatchPolicy": DramaDispatchSelectedOnly, "scope": p.View.Scope})
		return repository.DramaCommandOutcome{ProjectID: projectID, State: model.DramaCommandAccepted, ResultJSON: string(result)}, nil
	})
	if err != nil {
		if callbackFailure != nil {
			row, replayed, rejectedErr := s.settleDramaCommandRejection(ctx, intent, callbackFailure)
			if rejectedErr != nil {
				return DramaCommandReceipt{}, rejectedErr
			}
			if rejectedErr = readDramaCommandRejection(row); rejectedErr != nil {
				return DramaCommandReceipt{}, rejectedErr
			}
			return dramaCommandView(row, replayed), nil
		}
		return DramaCommandReceipt{}, dramaCommandError(err)
	}
	if err := readDramaCommandRejection(row); err != nil {
		return DramaCommandReceipt{}, err
	}
	s.wakeDramaScheduler()
	return dramaCommandView(row, replayed), nil
}
