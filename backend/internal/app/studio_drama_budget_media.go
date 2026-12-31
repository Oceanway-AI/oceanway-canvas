package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"gorm.io/gorm"
	"net/http"
	"strconv"
	"strings"
	"time"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platformintegration"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/repository"
)

type studioDramaMediaModel struct {
	Variants    []platformintegration.ModelSelection
	CapRevision string
	Connection  int64
	Caps        ModelCapabilityConfig
	Defaults    map[string]any
}

// Only roles in the same alternative can be used together.
func studioDramaVideoSupply(variants []platformintegration.ModelSelection) (int, string) {
	mode := ""
	preferred := -1
	for i, selected := range variants {
		v := selected.NativeRequest
		if !selected.GenerationV1 || v == nil || selected.Kind != "video" {
			continue
		}
		options, err := v.Alternatives()
		if err != nil {
			continue
		}
		if len(options) == 0 {
			options = []platformintegration.NativeSupplyAlternative{{References: v.References, Materials: v.Materials}}
		}
		for _, option := range options {
			first, multi := false, false
			if option.Materials != nil && option.Materials.MaxItems != nil && *option.Materials.MaxItems < 2 {
				continue
			}
			for _, slot := range option.References {
				first = first || slot.Role == "first_frame" && (slot.MaxItems == nil || *slot.MaxItems > 0)
				multi = multi || slot.Role == "reference_image" && slot.MaxItems != nil && *slot.MaxItems > 1
			}
			if !multi {
				continue
			}
			if first {
				return i, protocol.DramaTailFrameOmni
			}
			if preferred < 0 {
				mode, preferred = protocol.DramaTailFrameReference, i
			}
		}
	}
	return preferred, mode
}

// Project the same native supply used for Drama references. The catalog's
// default variant may describe only hard frame inputs (e.g. adaptive ratio).
func studioDramaVideoProfile(media studioDramaMediaModel, name string) (dramaVideoProfile, error) {
	caps := media.Caps
	preferred, mode := studioDramaVideoSupply(media.Variants)
	if preferred >= 0 && len(media.Variants[preferred].Schema) > 0 {
		chosen := media.Variants[preferred]
		projection := studioCapabilityProjection(chosen)
		studioProjectReferenceChoices(projection["video"].(map[string]any), []platformintegration.ModelSelection{chosen})
		raw, err := json.Marshal(projection)
		if err != nil {
			return dramaVideoProfile{}, err
		}
		caps = ModelCapabilityConfig{}
		if err := json.Unmarshal(raw, &caps); err != nil {
			return dramaVideoProfile{}, err
		}
	}
	profile, err := dramaProfileFromCapability(&caps, name)
	if err == nil && mode != "" {
		profile.video.referenceContract = &protocol.VideoReferenceContract{DramaTailFrame: mode}
	}
	return profile, err
}

func studioDramaManagedVariants(item platformclient.Model) []platformintegration.ModelSelection {
	var p platformintegration.MediaProfile
	if json.Unmarshal(item.MediaGenerationProfile, &p) != nil {
		return nil
	}
	var variants []platformintegration.ModelSelection
	for _, v := range p.Variants {
		if selected, err := platformintegration.SelectModelFromProfile(item, v.ID, p); err == nil && selected.GenerationV1 {
			variants = append(variants, selected)
		}
	}
	// A budget sample has no actual artwork yet. Try the production supply
	// before an unrelated default that also accepts an empty list of images.
	if preferred, _ := studioDramaVideoSupply(variants); preferred > 0 {
		selected := variants[preferred]
		copy(variants[1:preferred+1], variants[:preferred])
		variants[0] = selected
	}
	return variants
}

func loadDramaMediaContract(ctx context.Context, s *Service, sess platformclient.SessionContext, row platformclient.Model) (studioDramaMediaModel, error) {
	var out studioDramaMediaModel
	var pr platformintegration.PublishedPrice
	if err := json.Unmarshal(row.Price, &pr); err != nil {
		return out, err
	}
	rows, _, e := studioReadCatalogSummaries(platformclient.ModelSummaryQuery{Query: row.ModelName, ModelType: row.ModelType, Limit: 50}, func(q platformclient.ModelSummaryQuery) (platformclient.Result[platformclient.ModelSummaryPage], error) {
		return s.studioGateway(ctx).Client.ModelSummaries(ctx, sess, q)
	}, func(m platformclient.ModelSummary) bool { return m.ModelName == row.ModelName })
	if e != nil {
		return out, studioCatalogError(e)
	}
	if len(rows) != 1 || rows[0].PriceVersion != pr.Version {
		return out, NewAppError(409, "模型目录已变化")
	}
	q := studioSummaryDetailQuery(rows[0], "")
	res, e := s.studioGateway(ctx).Client.ModelDetail(ctx, sess, q)
	if e != nil {
		return out, studioCatalogError(e)
	}
	if e = studioValidateCatalogDetail(res.Data, q); e != nil {
		return out, e
	}
	return studioDramaMediaFromDetail(res.Data)
}

func studioDramaMediaFromDetail(detail platformclient.ModelDetail) (studioDramaMediaModel, error) {
	out, err := studioDramaPlanningMedia(detail)
	if err == nil && len(out.Variants) == 0 {
		return out, BadAuthRequest("未发布受管媒体变体：" + detail.Model.ModelName)
	}
	return out, err
}

// Planning can still count shots for a saved model that is no longer
// executable. Price previews and actual work must require managed variants.
func studioDramaPlanningMedia(detail platformclient.ModelDetail) (studioDramaMediaModel, error) {
	var out studioDramaMediaModel
	out.CapRevision, out.Connection = detail.CapabilityRevision, detail.ConnectionRevision
	if out.CapRevision == "" || out.Connection <= 0 {
		return out, BadAuthRequest("受管模型缺少发布版本")
	}
	out.Variants = studioDramaManagedVariants(detail.Model)
	pub := studioCatalogPublicModel(detail.Model, nil)
	b, _ := json.Marshal(pub.CapabilityConfig)
	if err := json.Unmarshal(b, &out.Caps); err != nil {
		return out, err
	}
	out.Defaults = pub.DefaultOptions
	return out, nil
}

func dramaBudgetRefused(err error, request string) bool {
	var me *platformclient.MediaGenerationError
	if errors.As(err, &me) {
		return me.RejectedBeforeDispatch && me.Failure != nil && me.Failure.Code == "run_budget_exhausted" && me.RequestID == request
	}
	return false
}

func (s *Service) StudioDramaBudget(ctx context.Context, owner, id string) (platformclient.RunBudgetBalance, error) {
	var out platformclient.RunBudgetBalance
	if _, _, e := s.dramaForUser(owner, id); e != nil {
		return out, e
	}
	a, e := s.readStudioDramaAuthority(owner, id)
	if e != nil {
		return out, e
	}
	ctx, e = s.storedProductContext(ctx, a.Product)
	if e != nil {
		return out, e
	}
	if a.BudgetID == "" || a.Payer != owner {
		return out, BadAuthRequest("作品未绑定整剧预算")
	}
	grant, e := s.decryptSettingSecret(a.grant)
	if e != nil {
		return out, e
	}
	b, e := s.studioGateway(ctx).Client.RunBudgetBalance(ctx, platformclient.ExecutionContext{Authorization: grant}, a.BudgetID)
	if e != nil {
		return out, studioCatalogError(e)
	}
	if b.Data.ID != a.BudgetID || b.Data.ObjectID != id || b.Data.StartCommandID != a.StartID || b.Data.MaxPoints != a.MaxPoints {
		return out, NewAppError(409, "返回的不是原作品预算")
	}
	return b.Data, nil
}

func (r *dramaRun) submitBudgetedMedia(job *model.DramaJob, req CreateTaskRequest) (*model.Task, error) {
	a := r.platformRun
	media, ok := a.Media[req.Model]
	if !ok || !strings.HasPrefix(req.Type, "canvas_") {
		return nil, BadAuthRequest("当前预算未授权此受管型号")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	ctx, err := r.s.storedProductContext(ctx, a.Product)
	if err != nil {
		return nil, err
	}
	selected, body, err := r.s.compileStudioDramaMedia(ctx, r.project.UserID, req, media)
	if err != nil {
		return nil, err
	}
	if err := validateDramaPreviewDispatch(job, selected, body, media); err != nil {
		return nil, err
	}
	return r.persistAndSendDramaMedia(ctx, job, req, selected, body, media)
}

func (s *Service) compileStudioDramaMedia(ctx context.Context, owner string, req CreateTaskRequest, media studioDramaMediaModel) (platformintegration.ModelSelection, []byte, error) {
	var body []byte
	var selected platformintegration.ModelSelection
	for _, v := range media.Variants {
		if !v.GenerationV1 || req.Type != "canvas_"+v.Kind {
			continue
		}
		if b, err := s.studioDramaVariantBody(ctx, owner, req, v); err == nil {
			selected, body = v, b
			break
		}
	}
	if body == nil {
		return selected, nil, BadAuthRequest("原生作业参数与受管媒体合同不相容")
	}
	return selected, body, nil
}

// The estimate sample, segment quote and dispatch bind the same model parameters.
// Probing a different variant must not modify the stored request.
func (s *Service) studioDramaVariantBody(ctx context.Context, owner string, req CreateTaskRequest, v platformintegration.ModelSelection) ([]byte, error) {
	encoded, err := json.Marshal(req.Input)
	if err != nil {
		return nil, err
	}
	req.Input = nil
	if err = json.Unmarshal(encoded, &req.Input); err != nil {
		return nil, err
	}
	cfg, _ := req.Input["config"].(map[string]any)
	if cfg == nil || cfg["channelId"] != StudioPlatformChannelID || req.Model != v.Name || req.Type != "canvas_"+v.Kind {
		return nil, BadAuthRequest("受管媒体型号与请求不一致")
	}
	if v.NativeRequest != nil {
		params, compatible := dramaNativeParameters(v, cfg)
		if !compatible {
			return nil, BadAuthRequest("模型未提供所选规格")
		}
		cfg["nativeVariantId"], cfg["nativeParameters"] = v.ID, params
	}
	return s.studioMediaBody(ctx, owner, req, v)
}

func dramaNativeParameters(v platformintegration.ModelSelection, cfg map[string]any) (map[string]any, bool) {
	params := map[string]any{}
	bind := func(key string, paths ...string) bool {
		val, exists := cfg[key]
		if !exists || val == "" {
			return true
		}
		for _, p := range paths {
			if v.Bindings[p] != p {
				continue
			}
			if s, ok := val.(string); ok {
				switch key {
				case "videoSeconds", "count":
					n, e := strconv.Atoi(s)
					if e != nil {
						return false
					}
					val = n
				case "videoGenerateAudio":
					b, e := strconv.ParseBool(s)
					if e != nil {
						return false
					}
					val = b
				}
			}
			params[p] = val
			return true
		}
		return false
	}
	if v.Kind == "video" {
		// OAC always carries the audio switch. An absent native switch is
		// compatible with off only. Never drop an explicit request for sound.
		audio := bind("videoGenerateAudio", "/generate_audio", "/metadata/generate_audio", "/audio")
		if !audio {
			audio = cfg["videoGenerateAudio"] == "false" || cfg["videoGenerateAudio"] == false
		}
		return params, audio && bind("videoSeconds", "/duration", "/seconds") && bind("size", "/metadata/aspect_ratio", "/aspect_ratio", "/ratio", "/size") && bind("vquality", "/metadata/resolution", "/resolution")
	}
	if !bind("size", "/size") || !bind("count", "/n") {
		return nil, false
	}
	// OAC also carries a size tier. A published size preset can encode it
	// without a separate native resolution property.
	if tier, ok := cfg["imageResolution"].(string); ok && tier != "" {
		size, _ := params["/size"].(string)
		for _, p := range v.NativeRequest.SizePresets {
			val, _ := platformintegration.NativeValue(p.Values, "/size")
			if size != "" && val == size && p.Resolution == tier {
				return params, true
			}
		}
		return params, bind("imageResolution", "/resolution")
	}
	return params, true
}

func (r *dramaRun) persistAndSendDramaMedia(ctx context.Context, job *model.DramaJob, req CreateTaskRequest, sel platformintegration.ModelSelection, body []byte, media studioDramaMediaModel) (*model.Task, error) {
	a := r.platformRun
	id := studioTaskID(r.project.UserID, fmt.Sprintf("drama:%s:%d:%s", job.ID, job.Attempt, job.TaskID))
	cmd := platformclient.MediaCommand{ReceiptContract: platformclient.MediaTaskFundingReceiptV1, RequestID: "studio-" + id, ProductTaskID: r.project.ID, Model: sel.Name, VariantID: sel.ID, NativeRequest: body, Consumption: &platformclient.MediaGenerationConstraints{ExpectedPriceVersion: sel.Price.Version, ExpectedCapabilityRevision: media.CapRevision, ExpectedConnectionRevision: media.Connection}}
	input, e := studioPublicTaskInput(sel.Kind, req)
	if e != nil {
		return nil, e
	}
	now := time.Now()
	task := model.Task{PlatformProduct: r.platformRun.Product, ID: id, UserID: r.project.UserID, ProjectID: r.project.ID, Type: req.Type, Operation: req.Operation, Provider: "platform", Model: sel.Name, Prompt: req.Prompt, InputJSON: input, Status: model.TaskStatusRunning, Stage: "正在提交生成", StartedAt: &now, PlatformGenerationRequest: cmd.RequestID}
	bound := *job
	grant, e := r.s.decryptSettingSecret(a.grant)
	if e != nil || !strings.HasPrefix(grant, "exb_") {
		return nil, Forbidden("缺少原作品的预算委托")
	}
	policy, e := r.s.RuntimePolicy()
	if e != nil {
		return nil, e
	}
	var first bool
	e = r.s.repo.Transaction(func(repo *repository.Repository) error {
		running, err := repo.RunningDramaForDispatch(r.project.ID, job.ID)
		if err != nil {
			return err
		}
		if !running {
			return repository.ErrDramaJobChanged
		}
		if job.Kind == model.DramaJobSegmentVideo {
			// A retained execution resumes its original request even if assets
			// changed later. Only a new child is subject to this admission check.
			if _, err := repo.StudioExecution(task.UserID, id); errors.Is(err, gorm.ErrRecordNotFound) {
				state, err := loadDramaEpisodeAssets(repo, r.project.ID, job.EpisodeID)
				if err != nil {
					return err
				}
				if !state.Ready {
					return errDramaVideoWaiting
				}
			} else if err != nil {
				return err
			}
		}
		if err := bindDramaRunningTask(repo, &bound, id); err != nil {
			return err
		}
		// Keep the local intent hash compatible with already registered children.
		wire, _ := json.Marshal(cmd)
		frozen, err := r.s.freezeMediaOrigin(repo, &task, r.project.ID, &cmd)
		if err != nil {
			return err
		}
		first, err = repo.RegisterStudioGeneration(model.StudioExecution{UserID: task.UserID, TaskID: id, CommandID: cmd.RequestID, State: "generation_v1", IntentHash: fmt.Sprintf("%x", sha256.Sum256(wire)), EnvelopeEncrypted: frozen, AuthorizationEncrypted: a.grant, Released: true}, &task, policy.Task.ActiveTaskLimit)
		return err
	})
	if e != nil {
		return nil, e
	}
	*job = bound
	if first {
		auth := platformclient.MediaGenerationAuth{Execution: &platformclient.ExecutionContext{Authorization: grant}}
		g, err := r.s.studioGateway(ctx).Client.GenerateMedia(ctx, auth, cmd)
		switch {
		case err == nil:
			e = r.s.projectStudioGeneration(ctx, &task, auth, g, &platformclient.Response{Header: make(http.Header)})
		case dramaBudgetRefused(err, cmd.RequestID):
			e = r.s.repo.Transaction(func(repo *repository.Repository) error {
				if err := repo.UpdateDramaProduction(task.ProjectID, map[string]any{"status": model.DramaStatusWaiting, "pause_reason": "run_budget_exhausted"}); err != nil {
					return err
				}
				return repo.RejectStudioGeneration(&task, "run_budget_exhausted", "")
			})
			r.production.Status, r.production.PauseReason = model.DramaStatusWaiting, "run_budget_exhausted"
		default:
			if known, x := r.s.studioGenerationRejection(&task, err); known {
				e = x
			} else {
				e = r.s.repo.MarkStudioGenerationUnknown(&task, studioMediaSubmissionDiagnostic(g.Response, false, task.ID))
			}
		}
	}
	// Once bound, a lost response must not make the scheduler recreate the child.
	if e != nil {
		return &task, &dramaSyncDeferred{err: e}
	}
	return &task, nil
}

func (r *dramaRun) readOriginalMedia(t *model.Task) error {
	grant, e := r.s.decryptSettingSecret(r.platformRun.grant)
	if e != nil {
		return e
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	auth := platformclient.MediaGenerationAuth{Execution: &platformclient.ExecutionContext{Authorization: grant}}
	g, e := r.s.readStudioGenerationReceipt(ctx, t, auth)
	if e != nil {
		if errors.Is(e, errStudioGenerationReadDeferred) {
			return nil
		}
		if rejected, err := r.s.studioGenerationRejection(t, e); rejected {
			return err
		}
		return &dramaSyncDeferred{err: e}
	}
	return r.s.projectStudioGeneration(ctx, t, auth, g, &platformclient.Response{Header: make(http.Header)})
}
