package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platformintegration"
	"yingce/backend/internal/production"
	"yingce/backend/internal/repository"
)

type studioDramaAuthority struct {
	BudgetID, MaxPoints, StartID, Payer, Workspace string
	Product                                        string
	Media                                          map[string]studioDramaMediaModel
	Models                                         map[string]platformintegration.ModelSelection
	Video                                          *ModelCapabilityConfig
	VideoName                                      string
	Expires                                        int64
	grant                                          string
}

// Freeze the chosen models and the original OAC project in the same transaction.
// New work always uses the original budgeted grant. No browser session is persisted.
func (s *Service) StartStudioDrama(ctx context.Context, session platformclient.SessionContext, owner, draftID string, req CreateDramaRequest) (_ DramaSummary, failure error) {
	return s.startStudioDrama(ctx, session, owner, draftID, req, nil, nil)
}

func (s *Service) startStudioDrama(ctx context.Context, session platformclient.SessionContext, owner, draftID string, req CreateDramaRequest, scope *dramaCommandScope, command *model.DramaCommand) (_ DramaSummary, failure error) {
	ctx = s.domainContext(ctx, "drama")
	stage := "validation"
	defer func() {
		if failure != nil {
			slog.Warn("studio drama admission failed", "project", draftID, "stage", stage, "error_type", fmt.Sprintf("%T", failure))
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if !studioMaterialID.MatchString(req.CommandID) {
		return DramaSummary{}, BadAuthRequest("缺少本次开工编号")
	}
	if req.BudgetMicrocredits <= 0 {
		return DramaSummary{}, BadAuthRequest("开工前请填写大于 0 的整剧预算上限")
	}
	id := draftID
	if id == "" {
		id = studioTaskID(owner, "drama:"+req.CommandID)
	}
	bytes, err := json.Marshal(req)
	if err != nil {
		return DramaSummary{}, err
	}
	hash := fmt.Sprintf("%x", sha256.Sum256(bytes))
	release, acquired, err := s.coordinator.Acquire(ctx, "studio-drama-admit:"+id, 1, time.Minute)
	if err != nil {
		return DramaSummary{}, err
	}
	if !acquired {
		return DramaSummary{}, NewAppError(409, "正在确认原开工请求")
	}
	defer release()
	if previous, err := s.repo.StudioExecution(owner, id); err == nil {
		if previous.IntentHash != hash || previous.CommandID != "drama:"+req.CommandID {
			return DramaSummary{}, NewAppError(409, "此作品已有不同的开工请求")
		}
		var frozen studioDramaAuthority
		product := s.studioGateway(ctx).Product()
		if s.decryptStudioValue(previous.EnvelopeEncrypted, &frozen) != nil || frozen.Payer != owner || frozen.StartID != req.CommandID || frozen.Product != product && !(frozen.Product == "" && product == "studio") || scope != nil && frozen.Workspace != scope.Workspace {
			return DramaSummary{}, Forbidden("原开工请求不属于当前产品或付款空间")
		}
		if previous.State == "drama" {
			return s.DramaSummary(owner, id)
		}
		if previous.State == "drama_rejecting" || previous.State == "drama_rejected" {
			return s.resumeStudioDramaAdmissionRejection(ctx, previous, command)
		}
		if previous.State != "drama_admitting" {
			return DramaSummary{}, NewAppError(409, "原开工请求状态不可用于继续")
		}
		// The persisted authority is the source for an ambiguous admission. Do not
		// refresh its selected models or quote before recovering the original EXB.
		req.studioAuthorized = true
		creation, e := s.prepareDramaCreation(owner, id, req)
		if e != nil {
			return DramaSummary{}, e
		}
		stage = "recover_original_budget"
		return s.activateStudioDramaAdmission(ctx, session, owner, draftID, id, hash, req, creation, frozen, command)
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return DramaSummary{}, err
	}
	// An accepted original command is a read/recovery, not a new admission. A
	// later feature switch must not make it create a different work or budget.
	if !s.StudioNativePaidEnabled() {
		return DramaSummary{}, NewAppError(501, "短剧制作未开放")
	}
	if !s.StudioDramaRunBudgetEnabled() {
		return DramaSummary{}, NewAppError(503, "当前环境暂未开放整剧预算开工，草稿可继续保存")
	}
	if draftID != "" {
		_, p, err := s.dramaForUser(owner, id)
		if err != nil {
			return DramaSummary{}, err
		}
		if p.Status != model.DramaStatusDraft {
			return DramaSummary{}, BadAuthRequest("只能从未开工的草稿开工")
		}
		if err := checkDramaReadRevision(id, "production", id, req.ExpectedRevision, p.Revision); err != nil {
			return DramaSummary{}, err
		}
	}
	req.studioAuthorized = true
	c, err := s.prepareDramaCreation(owner, id, req)
	if err != nil {
		return DramaSummary{}, err
	}
	stage = "catalog"
	listed, err := s.studioGateway(ctx).Client.Models(ctx, session)
	if err != nil {
		return DramaSummary{}, studioCatalogError(err)
	}
	authority := studioDramaAuthority{Models: make(map[string]platformintegration.ModelSelection), VideoName: req.Settings.Models.Video.ModelKey, Media: map[string]studioDramaMediaModel{}, StartID: req.CommandID, Payer: owner, Product: s.studioGateway(ctx).Product()}
	selected := req.Settings.Models
	automatic := c.production.Status != model.DramaStatusDraft && parseDramaSettings(c.production.SettingsJSON).MediaMode == DramaMediaAuto
	for _, row := range listed.Data.Items {
		if row.ModelType == "image" || row.ModelType == "video" {
			choices := []DramaModelChoice{selected.Video, selected.Image, selected.CharacterImage, selected.SceneImage, selected.PropImage}
			for _, ch := range choices {
				if ch.ModelKey == row.ModelName && ch.ChannelID == StudioPlatformChannelID && ch.LogicalModelID == "" {
					stage = "media_contract_" + row.ModelType
					m, e := loadDramaMediaContract(ctx, s, session, row)
					if e != nil {
						if !automatic {
							continue
						} // 分步开工只准备文字；媒体执行仍须完整合同与报价。
						return DramaSummary{}, e
					}
					authority.Media[row.ModelName] = m
					break
				}
			}
		}
		switch row.ModelType {
		case "text":
			m, e := platformintegration.SelectModel(row, "")
			if e == nil {
				authority.Models[m.Name] = m
			}
		case "video":
			if row.ModelName != authority.VideoName {
				continue
			}
			pub := studioCatalogPublicModel(row, nil)
			raw, _ := json.Marshal(pub.CapabilityConfig)
			if pub.Available {
				_ = json.Unmarshal(raw, &authority.Video)
			}
		}
	}
	if automatic {
		if selected.Video.ChannelID != StudioPlatformChannelID || selected.Video.LogicalModelID != "" {
			return DramaSummary{}, BadAuthRequest("请选择平台视频模型")
		}
		p, err := (&dramaRun{s: s, platformRun: &authority}).videoProfile(selected.Video)
		if err != nil {
			return DramaSummary{}, BadAuthRequest(err.Error())
		}
		if issue := p.screen(req.Settings.AspectRatio, p.effectiveResolution(req.Settings.VideoResolution)).Issue; issue != "" {
			return DramaSummary{}, BadAuthRequest(issue)
		}
		if issue := p.continuityIssue(req.Settings); issue != "" {
			return DramaSummary{}, BadAuthRequest(issue)
		}
	}
	stage = "text_contract"
	frozen := map[string]platformintegration.ModelSelection{}
	for _, choice := range []DramaModelChoice{selected.Text, selected.textFor(DramaStepBible), selected.textFor(DramaStepScript), selected.textFor(DramaStepPrompt)} {
		m, ok := authority.Models[choice.ModelKey]
		if !ok || choice.ChannelID != StudioPlatformChannelID || choice.LogicalModelID != "" {
			return DramaSummary{}, BadAuthRequest("所选文字步骤模型未在当前账号发布")
		}
		if _, exists := frozen[m.Name]; !exists && m.TextCapability == nil {
			m.TextCapability, err = s.dramaTextCapability(ctx, session, m)
			if err != nil {
				return DramaSummary{}, err
			}
		} else if exists {
			continue
		}
		if m.TextCapability == nil || m.TextCapability.MaxOutputTokens <= 0 {
			return DramaSummary{}, BadAuthRequest("平台未发布文字模型的输出上限：" + m.Name)
		}
		frozen[m.Name] = m
	}
	authority.Models = frozen
	for _, kind := range []string{"character", "scene", "prop", "video"} {
		if !automatic {
			break
		}
		choice := selected.Video
		if kind != "video" {
			choice = selected.imageFor(kind)
		}
		if _, ok := authority.Media[choice.ModelKey]; !ok || choice.ChannelID != StudioPlatformChannelID || choice.LogicalModelID != "" {
			return DramaSummary{}, BadAuthRequest("所选媒体型号未发布受管能力")
		}
	}
	stage = "workspace"
	ws, _, e := s.StudioWorkspaceContext(ctx, session, &model.User{ID: owner, PlatformAuthenticated: true}, "", "", nil)
	if e != nil {
		return DramaSummary{}, e
	}
	if ws.WorkspaceKind != "personal" || !ws.Supported || ws.UserID != owner {
		return DramaSummary{}, Forbidden("原作品未绑定该付款空间")
	}
	if scope != nil && (ws.WorkspaceID != scope.Workspace || s.studioGateway(ctx).Product() != scope.Product) {
		return DramaSummary{}, Forbidden("开工期间付款空间已变化，请恢复原操作")
	}
	authority.Workspace = ws.WorkspaceID
	authority.MaxPoints = strings.TrimRight(strings.TrimRight(fmt.Sprintf("%d.%06d", req.BudgetMicrocredits/1000000, req.BudgetMicrocredits%1000000), "0"), ".")
	stage = "encrypt_authority"
	original, e := s.encryptStudioValue(authority)
	if e != nil {
		return DramaSummary{}, e
	}
	stage = "persist_intent"
	var intent *model.StudioExecution
	rootIntent := model.StudioExecution{TaskID: id, UserID: owner, CommandID: "drama:" + req.CommandID, IntentHash: hash, State: "drama_admitting", EnvelopeEncrypted: original}
	if command != nil {
		row, replayed, err := s.repo.PrepareDramaCommand(*command, func(repo *repository.Repository) error {
			var err error
			intent, err = repo.CreateStudioExecution(rootIntent)
			return err
		})
		e = err
		if err == nil && replayed {
			if err = readDramaCommandRejection(row); err != nil {
				return DramaSummary{}, err
			}
			return s.DramaSummary(owner, row.ProjectID)
		}
	} else {
		intent, e = s.repo.CreateStudioExecution(rootIntent)
	}
	if errors.Is(e, gorm.ErrRecordNotFound) {
		return DramaSummary{}, NewAppError(409, "此开工编号已绑定其他作品，请从原作品继续；新一轮制作请新建草稿")
	}
	if e != nil {
		return DramaSummary{}, e
	}
	var first studioDramaAuthority
	if intent.IntentHash != hash || s.decryptStudioValue(intent.EnvelopeEncrypted, &first) != nil || first.Payer != owner || first.Workspace != authority.Workspace || first.MaxPoints != authority.MaxPoints || first.StartID != req.CommandID {
		return DramaSummary{}, NewAppError(409, "制作预算意图已变化")
	}
	authority = first
	stage = "activate_budget"
	return s.activateStudioDramaAdmission(ctx, session, owner, draftID, id, hash, req, c, authority, command)
}

func (s *Service) activateStudioDramaAdmission(ctx context.Context, session platformclient.SessionContext, owner, draftID, id, hash string, req CreateDramaRequest, c *dramaCreation, authority studioDramaAuthority, command *model.DramaCommand) (DramaSummary, error) {
	g, err := s.studioGateway(ctx).Client.IssueBudgetedExecution(ctx, session, id, "", platformclient.RunBudget{ObjectID: id, StartCommandID: req.CommandID, MaxPoints: authority.MaxPoints})
	authority.BudgetID = g.Data.RunBudgetID
	if err != nil {
		return DramaSummary{}, studioCatalogError(err)
	}
	if g.Data.Product != s.studioGateway(ctx).Product() || g.Data.TaskReference != id || !strings.HasPrefix(g.Data.AuthorizationID, "exb_") || authority.BudgetID == "" || g.Data.ExpiresAt <= time.Now().Unix() || g.Data.RevokedAt != 0 {
		return DramaSummary{}, NewAppError(409, "项目执行授权无效")
	}
	authority.Expires = g.Data.ExpiresAt
	persist := func() error {
		auth, e := s.encryptSettingSecret(g.Data.AuthorizationID)
		if e != nil {
			return e
		}
		envelope, e := s.encryptStudioValue(authority)
		if e != nil {
			return e
		}
		return s.repo.Transaction(func(repo *repository.Repository) error {
			if draftID == "" {
				e = repo.CreateDramaProject(&c.project, c.chapters, &c.production, c.episodes...)
			} else {
				e = repo.ReplaceDramaDraft(&c.project, c.chapters, &c.production, c.episodes, req.ExpectedRevision)
			}
			if e != nil {
				return dramaEditRevisionError(id, e)
			}
			if e = repo.ActivateStudioDramaBudget(owner, id, hash, envelope, auth); e != nil {
				return e
			}
			if command != nil {
				_, _, e = repo.CompleteDramaCommand(*command, dramaCommandProjectOutcome(id, c.production.Revision, model.DramaCommandAccepted))
			}
			return e
		})
	}
	if err = persist(); err != nil {
		if draftID == "" && errors.Is(err, repository.ErrProjectNameConflict) {
			return s.rejectStudioDramaNameAdmission(ctx, owner, id, hash, authority, g.Data.AuthorizationID, command)
		}
		if errors.Is(err, repository.ErrProjectNameConflict) {
			return DramaSummary{}, dramaNameConflict()
		}
		// An ambiguous commit must never revoke authority for an already accepted run.
		if _, check := s.repo.StudioExecution(owner, id); errors.Is(check, gorm.ErrRecordNotFound) {
			_, _ = s.studioGateway(ctx).Client.ReleaseExecution(ctx, g.Data.AuthorizationID)
		}
		return DramaSummary{}, err
	}
	s.wakeDramaScheduler()
	return s.DramaSummary(owner, id)
}

func (s *Service) validateStudioDramaSettings(owner, id string, settings DramaSettings) error {
	if cached, err := s.readStudioDramaCachedAuthority(owner, id); err == nil {
		if err := s.validateStudioDramaSettingsAuthority(settings, cached); err == nil {
			return nil
		}
	}
	choices := settings.Models
	if err := s.extendStudioDramaModels(owner, id, map[string][]DramaModelChoice{
		"text":  {choices.Text, choices.textFor(DramaStepBible), choices.textFor(DramaStepScript), choices.textFor(DramaStepPrompt)},
		"image": {choices.imageFor("character"), choices.imageFor("prop"), choices.imageFor("scene")}, "video": {choices.Video},
	}); err != nil {
		return err
	}
	authority, err := s.readStudioDramaAuthority(owner, id)
	if err != nil {
		return err
	}
	return s.validateStudioDramaSettingsAuthority(settings, authority)
}

func (s *Service) readStudioDramaCachedAuthority(owner, id string) (*studioDramaAuthority, error) {
	root, err := s.repo.StudioExecution(owner, id)
	if err != nil {
		return nil, err
	}
	var authority studioDramaAuthority
	if err := s.decryptStudioValue(root.EnvelopeEncrypted, &authority); err != nil {
		return nil, err
	}
	return &authority, nil
}

func (s *Service) validateStudioDramaSettingsAuthority(settings DramaSettings, authority *studioDramaAuthority) error {
	models := settings.Models
	for _, choice := range []DramaModelChoice{models.Text, models.textFor(DramaStepBible), models.textFor(DramaStepScript), models.textFor(DramaStepPrompt)} {
		selected, ok := authority.Models[choice.ModelKey]
		if !ok || choice.ChannelID != StudioPlatformChannelID || choice.LogicalModelID != "" || selected.TextCapability == nil {
			return BadAuthRequest("文字型号未包含在本次作品执行授权中：" + choice.ModelKey)
		}
	}
	run := dramaRun{s: s, settings: settings, platformRun: authority}
	for _, kind := range []string{"character", "prop", "scene"} {
		choice := models.imageFor(kind)
		if choice.Empty() && settings.MediaMode == DramaMediaManual {
			continue
		}
		if _, ok := authority.Media[choice.ModelKey]; !ok || choice.ChannelID != StudioPlatformChannelID || choice.LogicalModelID != "" {
			return BadAuthRequest("图片型号未包含在本次作品执行授权中：" + choice.ModelKey)
		}
		if request := run.imageRequest(kind); request.Issue != "" {
			return BadAuthRequest(request.Issue)
		}
	}
	if models.Video.Empty() && settings.MediaMode == DramaMediaManual {
		return nil
	}
	profile, err := run.videoProfile(models.Video)
	if err != nil {
		return err
	}
	if issue := profile.screen(settings.AspectRatio, profile.effectiveResolution(settings.VideoResolution)).Issue; issue != "" {
		return BadAuthRequest(issue)
	}
	if issue := profile.continuityIssue(settings); issue != "" {
		return BadAuthRequest(issue)
	}
	return nil
}

func (s *Service) dramaBudgetExhausted(row *model.DramaProduction) (bool, error) {
	if !s.UsesPlatformIdentity() {
		return false, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	budget, err := s.StudioDramaBudget(ctx, row.UserID, row.ProjectID)
	if err != nil {
		return false, err
	}
	return strings.Trim(budget.RemainingPoints, "0.") == "", nil
}

func (s *Service) readStudioDramaAuthority(owner, id string) (*studioDramaAuthority, error) {
	root, err := s.repo.StudioExecution(owner, id)
	if err != nil {
		return nil, err
	}
	if root.State != "drama" || root.Released {
		return nil, NewAppError(409, "作品执行授权已结束")
	}
	var a studioDramaAuthority
	if err = s.decryptStudioValue(root.EnvelopeEncrypted, &a); err != nil {
		return nil, err
	}
	a.grant = root.AuthorizationEncrypted
	return &a, nil
}

func (s *Service) dramaTextCapability(ctx context.Context, session platformclient.SessionContext, m platformintegration.ModelSelection) (*platformclient.TextCapability, error) {
	rows, _, e := studioReadCatalogSummaries(platformclient.ModelSummaryQuery{Query: m.Name, ModelType: "text", Limit: 50}, func(q platformclient.ModelSummaryQuery) (platformclient.Result[platformclient.ModelSummaryPage], error) {
		return s.studioGateway(ctx).Client.ModelSummaries(ctx, session, q)
	}, func(row platformclient.ModelSummary) bool { return row.ModelName == m.Name })
	if e != nil {
		return nil, studioCatalogError(e)
	}
	if len(rows) != 1 || rows[0].PriceVersion != m.Price.Version {
		return nil, NewAppError(409, "文字模型目录版本已变化")
	}
	q := studioSummaryDetailQuery(rows[0], "")
	d, e := s.studioGateway(ctx).Client.ModelDetail(ctx, session, q)
	if e != nil {
		return nil, studioCatalogError(e)
	}
	if e = studioValidateCatalogDetail(d.Data, q); e != nil {
		return nil, e
	}
	return d.Data.Model.TextCapability(), nil
}

func dramaStoppedAtOutputLimit(raw []byte) bool {
	var r struct {
		Stop    string `json:"stop_reason"`
		Choices []struct {
			Finish string `json:"finish_reason"`
		} `json:"choices"`
		Incomplete struct {
			Reason string `json:"reason"`
		} `json:"incomplete_details"`
	}
	return json.Unmarshal(raw, &r) == nil && (r.Stop == "max_tokens" || len(r.Choices) == 1 && r.Choices[0].Finish == "length" || r.Incomplete.Reason == "max_output_tokens")
}

// A paid replacement is distinct from replay. Only a proven truncated,
// completed first attempt can be replaced, on the same work and grant.
func (s *Service) RegenerateTruncatedStudioBible(ctx context.Context, session platformclient.SessionContext, owner, id string) (map[string]bool, error) {
	return s.regenerateTruncatedStudioBible(ctx, session, owner, id, s.repo, true, nil)
}

func (s *Service) regenerateTruncatedStudioBible(ctx context.Context, session platformclient.SessionContext, owner, id string, repo *repository.Repository, resume bool, capability *platformclient.TextCapability) (map[string]bool, error) {
	_, p, e := s.dramaForUser(owner, id)
	if e != nil {
		return nil, e
	}
	if !s.StudioDramaRunBudgetEnabled() || p.Status != model.DramaStatusWaiting || p.Stage != model.DramaStageBible {
		return nil, NewAppError(409, "当前作品不在改编暂停阶段")
	}
	a, e := s.readStudioDramaAuthority(owner, id)
	if e != nil {
		return nil, e
	}
	if a.BudgetID == "" || a.Payer != owner || a.Expires <= time.Now().Unix() {
		return nil, Forbidden("原预算授权不可用")
	}
	j, e := repo.LatestDramaJob(id, model.DramaJobBible, "")
	if e != nil {
		return nil, e
	}
	if j.Attempt != 0 || j.Status != model.DramaJobFailed || j.TaskID == "" {
		return nil, NewAppError(409, "该次截断结果已处理或作业状态已变化")
	}
	t, e := repo.TaskForUser(owner, j.TaskID)
	if e != nil {
		return nil, e
	}
	x, e := repo.StudioExecution(owner, t.ID)
	if e != nil {
		return nil, e
	}
	var env studioExecutionEnvelope
	if e = s.decryptStudioValue(x.EnvelopeEncrypted, &env); e != nil {
		return nil, e
	}
	var body struct {
		Max    int `json:"max_tokens"`
		Output int `json:"max_output_tokens"`
	}
	var result struct {
		Text  string
		Usage struct{ Output int }
	}
	var receipt []byte
	if e = s.decryptStudioValue(x.ResponseEncrypted, &receipt); e != nil {
		return nil, e
	}
	if !dramaStoppedAtOutputLimit(receipt) {
		return nil, NewAppError(409, "原任务没有输出截断回执")
	}
	if json.Unmarshal(env.Body, &body) != nil || json.Unmarshal([]byte(t.ResultJSON), &result) != nil || env.DramaBudgetID != a.BudgetID || t.ProjectID != id || t.Status != model.TaskStatusSucceeded || x.State != "completed" || max(body.Max, body.Output) != 4096 || result.Usage.Output != 4096 {
		return nil, NewAppError(409, "没有可验证的截断记录或可用的更长输出规格")
	}
	if _, err := production.ParseBible(result.Text); err == nil || !strings.HasPrefix(strings.TrimSpace(result.Text), "{") || json.Valid([]byte(result.Text)) {
		return nil, NewAppError(409, "原任务不是残缺 JSON，请先重放原结果")
	}
	old := j.TaskID
	m, ok := a.Models[t.Model]
	if !ok {
		return nil, Forbidden("原模型委托不匹配")
	}
	root, e := repo.StudioExecution(owner, id)
	if e != nil {
		return nil, e
	}
	cap := capability
	if cap == nil {
		cap, e = s.dramaTextCapability(ctx, session, m)
		if e != nil {
			return nil, e
		}
	}
	if cap == nil || cap.MaxOutputTokens <= 4096 {
		return nil, NewAppError(409, "模型没有发布更长输出规格")
	}
	m.TextCapability = cap
	a.Models[t.Model] = m
	updated, e := s.encryptStudioValue(a)
	if e != nil {
		return nil, e
	}
	recordDramaAttempt(j, old, string(t.Status), "原输出已到上限")
	j.Status, j.TaskID, j.Error, j.FinishedAt, j.StartedAt, j.Attempt = model.DramaJobQueued, "", "", nil, nil, 1
	j.RunWhilePaused = !resume
	e = repo.Transaction(func(repo *repository.Repository) error {
		if e := repo.RefreshStudioDramaCapabilities(owner, id, root.EnvelopeEncrypted, updated); e != nil {
			return e
		}
		if err := repo.BindDramaJobTask(j, model.DramaJobFailed, old); err != nil {
			return err
		}
		if resume {
			return repo.UpdateDramaProduction(id, map[string]any{"status": model.DramaStatusRunning, "pause_reason": ""})
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	if resume {
		s.wakeDramaScheduler()
	}
	return map[string]bool{"queued": true}, nil
}

func (r *dramaRun) videoProfile(choice DramaModelChoice) (dramaVideoProfile, error) {
	if r.platformRun == nil {
		return r.s.dramaVideoProfile(choice)
	}
	if choice.ChannelID != StudioPlatformChannelID || choice.LogicalModelID != "" {
		return dramaVideoProfile{}, BadAuthRequest("视频型号与开工设置不一致")
	}
	if media, ok := r.platformRun.Media[choice.ModelKey]; ok && media.Caps.Video != nil {
		return studioDramaVideoProfile(media, choice.ModelKey)
	}
	if r.platformRun.VideoName != choice.ModelKey {
		return dramaVideoProfile{}, BadAuthRequest("该视频型号未在当前作品确认")
	}
	return dramaProfileFromCapability(r.platformRun.Video, choice.ModelKey)
}

func (s *Service) dramaProjectVideoProfile(projectID string, choice DramaModelChoice) (dramaVideoProfile, error) {
	if !s.UsesPlatformIdentity() {
		return s.dramaVideoProfile(choice)
	}
	project, err := s.repo.DramaProduction(projectID)
	if err != nil {
		return dramaVideoProfile{}, err
	}
	// Capability inspection supports local edits after a run ends. Dispatch
	// independently validates and locks the live execution root.
	authority, err := s.readStudioDramaCachedAuthority(project.UserID, projectID)
	if err != nil {
		return dramaVideoProfile{}, err
	}
	run := dramaRun{s: s, platformRun: authority}
	return run.videoProfile(choice)
}

// Read-only display/adoption may inspect the original frozen video contract
// after the EXB has ended. This helper never returns a usable grant and is not
// used by model admission or dispatch.
func (s *Service) dramaProjectPreviewVideoProfile(owner, projectID string, choice DramaModelChoice) (dramaVideoProfile, error) {
	ctx := s.domainContext(context.Background(), "drama")
	if !s.UsesPlatformIdentity() {
		return s.dramaVideoProfile(choice)
	}
	root, err := s.repo.StudioExecution(owner, projectID)
	if err != nil {
		return dramaVideoProfile{}, err
	}
	var authority studioDramaAuthority
	if err = s.decryptStudioValue(root.EnvelopeEncrypted, &authority); err != nil {
		return dramaVideoProfile{}, err
	}
	if authority.Payer != owner || authority.BudgetID == "" || authority.Product != s.studioGateway(ctx).Product() && !(authority.Product == "" && s.studioGateway(ctx).Product() == "studio") {
		return dramaVideoProfile{}, Forbidden("原作品视频合同归属不一致")
	}
	return (&dramaRun{s: s, platformRun: &authority}).videoProfile(choice)
}

func (r *dramaRun) submitStudioDramaJob(job *model.DramaJob, req CreateTaskRequest) (*model.Task, error) {
	a := r.platformRun
	if a == nil || a.BudgetID == "" || a.Expires <= time.Now().Unix() || !r.s.StudioDramaRunBudgetEnabled() {
		return nil, Forbidden("作品执行授权已失效")
	}
	if (req.Type == "canvas_image" || req.Type == "canvas_video") && a.BudgetID != "" {
		return r.submitBudgetedMedia(job, req)
	}
	m, ok := a.Models[req.Model]
	if req.Type != "canvas_text" || !ok {
		return nil, BadAuthRequest("该步骤没有已确认的平台执行授权")
	}
	if m.TextCapability == nil || m.TextCapability.MaxOutputTokens <= 0 {
		return nil, BadAuthRequest("平台未发布文字模型的输出上限：" + m.Name)
	}
	if req.Input == nil {
		req.Input = map[string]any{}
	}
	opts, ok := req.Input["textOptions"].(map[string]any)
	if !ok {
		if req.Input["textOptions"] != nil {
			return nil, BadAuthRequest("文字模型参数格式无效")
		}
		opts = map[string]any{}
		req.Input["textOptions"] = opts
	}
	if _, explicit := opts["maxOutputTokens"]; !explicit {
		opts["maxOutputTokens"] = m.TextCapability.MaxOutputTokens
	}
	body, err := studioTextBody(req, m)
	if err != nil {
		return nil, err
	}
	id := studioTaskID(r.project.UserID, fmt.Sprintf("drama:%s:%d:%s", job.ID, job.Attempt, job.TaskID))
	input, err := studioPublicTaskInput("text", req)
	if err != nil {
		return nil, err
	}
	t := model.Task{PlatformProduct: a.Product, ID: id, UserID: r.project.UserID, ProjectID: r.project.ID, Type: req.Type, Operation: req.Operation, Provider: "platform", Model: m.Name, Prompt: req.Prompt, InputJSON: input, Status: model.TaskStatusQueued, Stage: "等待平台模型"}
	frozen, err := r.s.encryptStudioValue(studioExecutionEnvelope{Product: t.PlatformProduct, Task: t, Selection: m, RequestID: "studio-" + id, Body: body, ContentType: "application/json", DramaBudgetID: a.BudgetID})
	if err != nil {
		return nil, err
	}
	policy, err := r.s.RuntimePolicy()
	if err != nil {
		return nil, err
	}
	bound := *job
	now := time.Now()
	bound.Status, bound.TaskID = model.DramaJobRunning, id
	if bound.StartedAt == nil {
		bound.StartedAt = &now
	}
	err = r.s.repo.Transaction(func(repo *repository.Repository) error {
		if err := repo.BindDramaJobTask(&bound, job.Status, job.TaskID); err != nil {
			return err
		}
		h := fmt.Sprintf("%x", sha256.Sum256(body))
		ex, e := repo.CreateStudioExecution(model.StudioExecution{TaskID: id, UserID: t.UserID, CommandID: "drama-step:" + id, State: "authorizing", Released: true, IntentHash: h, EnvelopeEncrypted: frozen})
		if e != nil {
			return e
		}
		if ex.IntentHash != h {
			return NewAppError(409, "作业内容与原请求不一致")
		}
		return repo.QueueStudioExecution(t, a.grant, policy.Task.ActiveTaskLimit)
	})
	if err != nil {
		return nil, err
	}
	*job = bound
	r.s.wakeTaskDispatcher()
	return &t, nil
}
