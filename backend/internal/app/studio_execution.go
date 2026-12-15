package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platformintegration"
	"yingce/backend/internal/repository"
)

type studioExecutionEnvelope struct {
	Product                string                                      `json:"product"`
	DramaBudgetID          string                                      `json:"dramaBudgetId,omitempty"`
	CommerceResultMetadata map[string]any                              `json:"commerceResultMetadata,omitempty"`
	OnDemandMedia          bool                                        `json:"onDemandMedia,omitempty"`
	Task                   model.Task                                  `json:"task"`
	Selection              platformintegration.ModelSelection          `json:"selection"`
	RequestID              string                                      `json:"requestId"`
	TextRetries            int                                         `json:"textRetries,omitempty"`
	ContentType            string                                      `json:"contentType"`
	Body                   []byte                                      `json:"body"`
	Consumption            *platformclient.MediaConsumptionConstraints `json:"consumption,omitempty"`
	ActualUsageBilling     bool                                        `json:"actualUsageBilling,omitempty"`
	AgentRunID             string                                      `json:"agentRunId,omitempty"`
	Catalog                []platformclient.Model                      `json:"catalog,omitempty"`
	CatalogVersion         string                                      `json:"catalogVersion,omitempty"`
	CatalogRevision        string                                      `json:"catalogRevision,omitempty"`
	CatalogSummaries       []platformclient.ModelSummary               `json:"catalogSummaries,omitempty"`
	CatalogDetails         []platformclient.ModelDetail                `json:"catalogDetails,omitempty"`
}

func (e *studioExecutionEnvelope) UnmarshalJSON(raw []byte) error {
	type wire studioExecutionEnvelope
	var saved wire
	if err := json.Unmarshal(raw, &saved); err != nil {
		return err
	}
	// Task.PlatformProduct is private in public Task JSON. Restore it from the
	// encrypted envelope before a retained admission queues that Task again.
	saved.Task.PlatformProduct = saved.Product
	*e = studioExecutionEnvelope(saved)
	return nil
}

func studioTaskID(userID, commandID string) string {
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte("studio-task\n"+userID+"\n"+commandID)).String()
}

func (s *Service) StudioTaskByCommand(userID, commandID, expectedUserID string) (*model.Task, error) {
	if !studioMaterialID.MatchString(commandID) {
		return nil, BadAuthRequest("任务命令标识无效")
	}
	if expectedUserID != "" && expectedUserID != userID {
		return nil, studioPreviewAccountChanged()
	}
	task, err := s.Task(userID, studioTaskID(userID, commandID))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		alias, e := s.repo.StudioActionAlias(userID, commandID)
		if e == nil {
			return s.Task(userID, alias.TaskID)
		}
		if !errors.Is(e, gorm.ErrRecordNotFound) {
			return nil, e
		}
		return nil, NotFound("未找到原任务")
	}
	return task, err
}

func (s *Service) StudioCreateTask(ctx context.Context, userID string, session platformclient.SessionContext, req CreateTaskRequest, verifiedSessionID ...string) (*model.Task, *platformclient.Response, error) {
	response := &platformclient.Response{Header: make(http.Header)}
	ctx, siteErr := s.projectSiteContext(ctx, userID, req.ProjectID)
	if siteErr != nil {
		return nil, response, siteErr
	}
	if err := s.authorizeSuiteTaskProject(ctx, session, userID, req.ProjectID, response); err != nil {
		return nil, response, err
	}
	if err := s.nativePaidAdmission(userID, req, true); err != nil {
		return nil, response, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if req.Platform != nil && req.Platform.ExpectedUserID != "" && req.Platform.ExpectedUserID != userID {
		return nil, response, studioPreviewAccountChanged()
	}
	if !studioMaterialID.MatchString(req.CommandID) {
		return nil, response, BadAuthRequest("请提供稳定的任务命令标识")
	}
	if s.IsDraining() {
		return nil, response, NewAppError(503, "服务正在维护，请稍后查询原任务")
	}
	if strings.HasPrefix(req.Operation, "cloud_agent") && req.admission == nil {
		return nil, response, BadAuthRequest("Agent 任务必须通过 Agent 接口创建")
	}
	hasReceipt := req.Platform != nil && (req.Platform.PreviewUserID != "" || req.Platform.PreviewBinding != "")
	intentRequest := req
	if hasReceipt {
		if err := s.verifyStudioPreviewAccount(userID, req); err != nil {
			return nil, response, err
		}
		// The receipt authenticates this request, not the stored creative intent.
		// Old commands remain recoverable with or without a refreshed receipt.
		options := *req.Platform
		options.PreviewUserID, options.PreviewBinding = "", ""
		intentRequest.Platform = &options
	}
	id := studioTaskID(userID, req.CommandID)
	intent, err := json.Marshal(intentRequest)
	if err != nil {
		return nil, response, BadAuthRequest("任务输入无效")
	}
	hash := fmt.Sprintf("%x", sha256.Sum256(intent))
	existing, err := s.repo.StudioExecution(userID, id)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, response, err
	}
	if err == nil {
		if existing.IntentHash != hash {
			return nil, response, NewAppError(409, "此任务命令已用于不同的创作意图")
		}
		if existing.State != "authorizing" {
			task, e := s.Task(userID, id)
			return task, response, e
		}
	} else {
		if err := s.ensureTaskProjectActive(userID, req.ProjectID); err != nil {
			return nil, response, err
		}
		dramaBudget, err := s.studioDramaCanvasBudget(ctx, userID, req.ProjectID, &session)
		if err != nil {
			return nil, response, err
		}
		scope := s.studioCatalogScope(ctx, userID, session, verifiedSessionID...)
		if !hasReceipt && s.studioMediaCatalog.requiresPreview(scope, req) {
			return nil, response, studioPreviewAccountChanged()
		}
		selected, e := s.studioSelectTaskModel(ctx, userID, session, req, response, scope)
		if e != nil {
			return nil, response, e
		}
		if dramaBudget != nil {
			if e := s.bindStudioDramaCanvasModel(userID, dramaBudget, selected); e != nil {
				return nil, response, e
			}
		}
		if req.Platform != nil && req.Platform.NativePaidConfirmed && req.Platform.ExpectedPriceVersion != selected.Price.Version {
			return nil, response, nativeQuoteStale()
		}
		if selected.GenerationV1 {
			return s.createStudioGeneration(ctx, userID, session, req, selected, id, hash, response, dramaBudget)
		}
		if dramaBudget != nil && selected.Kind != "text" {
			return nil, response, dramaCanvasBudgetUnavailable()
		}
		if req.Platform != nil && req.Platform.NativePaidConfirmed && selected.Kind != "text" {
			return nil, response, BadAuthRequest("该媒体模型暂不支持工作台按次收费生成")
		}
		if !hasReceipt && (req.Type == "canvas_image" || req.Type == "canvas_video") {
			return nil, response, studioPreviewAccountChanged()
		}
		var body []byte
		var commerceResultMetadata map[string]any
		if metadata, _ := req.Input["metadata"].(map[string]any); stringValue(metadata["source"]) == "ecommerce-agent" {
			chosen, result, err := s.StudioCommerceModels(ctx, session)
			result.AppendCookies(response.Header)
			if err != nil {
				return nil, response, err
			}
			if chosen.ModelKey == "" || chosen.ModelKey != selected.Name {
				return nil, response, BadAuthRequest("商品识图或策划模型已变化，请刷新工作区")
			}
			// Freeze only the native adapter's result context, not arbitrary caller metadata.
			native := map[string]any{"source": "ecommerce-agent", "stage": metadata["stage"], "ecommerceProjectId": req.ProjectID, "ecommerceFollowupRequested": metadata["ecommerceFollowupRequested"]}
			req.Input["metadata"] = native
			req.Prompt, e = s.prepareEcommerceWorkbenchTask(userID, req.Input, req.Prompt)
			if e != nil {
				return nil, response, e
			}
			commerceResultMetadata = native
		}
		var consumption *platformclient.MediaConsumptionConstraints
		if selected.Kind == "text" {
			materials := s.studioGateway(ctx).Client.CurrentMaterials(session)
			if dramaBudget != nil {
				grant, err := s.decryptSettingSecret(dramaBudget.Authority.grant)
				if err != nil {
					return nil, response, err
				}
				materials = s.studioGateway(ctx).Client.WorkerMaterials(platformclient.MaterialContext{ExecutionAuthorization: grant})
			}
			body, e = s.studioTextBodyWithMaterials(ctx, userID, materials, req, selected)
		} else {
			body, e = s.studioMediaBody(ctx, userID, req, selected)
			if e == nil {
				e = s.verifyStudioPreviewSelection(userID, req, selected, body)
			}
			if e == nil {
				var preview *platformclient.ConsumptionPreview
				preview, e = s.studioPreviewMedia(ctx, session, req, selected, body, response, true)
				if e == nil {
					consumption = studioMediaConsumption(preview, req.Platform)
				}
			}
		}
		if e != nil {
			return nil, response, e
		}
		publicInput, e := studioPublicTaskInput(selected.Kind, req)
		if e != nil {
			return nil, response, e
		}
		task := model.Task{PlatformProduct: s.studioGateway(ctx).Product(), ID: id, UserID: userID, ProjectID: req.ProjectID, Type: req.Type, Operation: req.Operation, Provider: "platform", Model: selected.Name, Prompt: req.Prompt, InputJSON: publicInput, Status: model.TaskStatusQueued, Stage: "等待平台任务调度", TraceID: req.TraceID, RequestID: req.RequestID, WorkbenchKind: workbenchKindFromTaskInput(req.Input, req.Type)}
		envelope := studioExecutionEnvelope{
			Product:                task.PlatformProduct,
			CommerceResultMetadata: commerceResultMetadata,
			Task:                   task, Selection: selected, RequestID: "studio-" + id, ContentType: "application/json", Body: body,
			Consumption: consumption, ActualUsageBilling: consumption != nil && consumption.WalletMaxPoints == "",
		}
		if dramaBudget != nil {
			envelope.DramaBudgetID = dramaBudget.Authority.BudgetID
		}
		encoded, e := s.encryptStudioValue(envelope)
		if e != nil {
			return nil, response, e
		}
		pending := model.StudioExecution{TaskID: id, UserID: userID, CommandID: req.CommandID, IntentHash: hash, EnvelopeEncrypted: encoded, State: "authorizing"}
		if dramaBudget != nil {
			pending.DramaProjectID, pending.AuthorizationEncrypted, pending.Released = dramaBudget.ProjectID, dramaBudget.Authority.grant, true
			e = s.registerStudioDramaCanvasChild(dramaBudget, userID, func(repo *repository.Repository) error {
				var err error
				existing, err = repo.CreateStudioExecution(pending)
				return err
			})
		} else {
			existing, e = s.repo.CreateStudioExecution(pending)
		}
		if e != nil {
			return nil, response, e
		}
		if existing.IntentHash != hash {
			return nil, response, NewAppError(409, "此任务命令已用于不同的创作意图")
		}
	}
	var envelope studioExecutionEnvelope
	if err := s.decryptStudioValue(existing.EnvelopeEncrypted, &envelope); err != nil {
		return nil, response, err
	}
	if envelope.Selection.Kind != "text" && !envelope.validMediaConsumption() {
		return nil, response, NewAppError(409, "原媒体消费版本未冻结，请重新确认报价")
	}
	if existing.DramaProjectID != "" {
		if envelope.DramaBudgetID == "" {
			return nil, response, dramaCanvasBudgetUnavailable()
		}
		if err = s.validateFrozenStudioDramaCanvasBudget(userID, req.ProjectID, existing.DramaProjectID); err != nil {
			return nil, response, err
		}
		policy, e := s.RuntimePolicy()
		if e != nil {
			return nil, response, e
		}
		err = s.repo.WithStudioDramaCanvasBudget(userID, req.ProjectID, existing.DramaProjectID, func(repo *repository.Repository) error {
			return repo.QueueStudioExecution(envelope.Task, existing.AuthorizationEncrypted, policy.Task.ActiveTaskLimit)
		})
		if err != nil {
			return nil, response, err
		}
		s.wakeTaskDispatcher()
		task, e := s.Task(userID, id)
		return task, response, e
	}
	if linked, e := s.studioDramaCanvasBudget(ctx, userID, req.ProjectID, &session); e != nil {
		return nil, response, e
	} else if linked != nil {
		return nil, response, dramaCanvasBudgetUnavailable()
	}
	grant, err := s.studioGateway(ctx).Client.IssueExecution(ctx, session, id)
	grant.Response.AppendCookies(response.Header)
	if err != nil {
		return nil, response, WrapAppError(503, "执行授权尚未确认，请查询或继续原任务", err)
	}
	if grant.Data.AuthorizationID == "" || grant.Data.TaskReference != id || grant.Data.Product != s.studioGateway(ctx).Product() || grant.Data.RevokedAt != 0 || grant.Data.ExpiresAt <= time.Now().Unix() {
		return nil, response, NewAppError(409, "原执行授权已失效，未提交生成请求")
	}
	auth, err := s.encryptSettingSecret(grant.Data.AuthorizationID)
	if err != nil {
		return nil, response, err
	}
	policy, err := s.RuntimePolicy()
	if err != nil {
		return nil, response, err
	}
	if err := s.repo.QueueStudioExecution(envelope.Task, auth, policy.Task.ActiveTaskLimit); err != nil {
		if errors.Is(err, repository.ErrActiveTaskLimit) {
			return nil, response, NewAppError(429, "正在执行的任务过多，请稍后继续原任务")
		}
		return nil, response, err
	}
	s.wakeTaskDispatcher()
	task, err := s.Task(userID, id)
	return task, response, err
}

// Called after native input validation. Keep local identities for the original
// Task/history reference scanner without publishing protocol bytes or access URLs.
func studioPublicTaskInput(kind string, req CreateTaskRequest) (string, error) {
	input, err := studioDecodeInput(req)
	if err != nil {
		return "", err
	}
	refs := append(append(append([]providerMedia{}, input.ReferenceImages...), input.ReferenceVideos...), input.ReferenceAudios...)
	if input.Mask != nil {
		refs = append(refs, *input.Mask)
	}
	seen := map[string]bool{}
	ids := []string{}
	for _, ref := range refs {
		id, ok := strings.CutPrefix(ref.StorageKey, "resource:")
		if !ok || id == "" {
			return "", BadAuthRequest("参考素材缺少固定资源标识")
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	public := map[string]any{"mode": kind, "metadata": studioTaskMetadata(req.Input)}
	if kind == "video" {
		// The sorted protection index mixes image, audio and video IDs. Keep
		// image slots separately, after native frame resolution, for history.
		public["referenceImages"] = studioVideoImageSlots(input)
	}
	if len(ids) > 0 {
		public["referenceResourceIds"] = ids
	}
	raw, err := json.Marshal(public)
	return string(raw), err
}

func studioTaskMetadata(input map[string]any) map[string]any {
	source, _ := input["metadata"].(map[string]any)
	metadata := map[string]any{}
	for _, key := range []string{"clientOperationId", "nodeId", "sourceNodeId", "studioPendingRunId", "conversationId", "messageId", "batchId", "batchIndex", "batchCount", "source"} {
		if v, ok := source[key]; ok {
			metadata[key] = v
		}
	}
	// The native adapter replaces caller metadata with the owned server draft.
	// The original ecommerce page needs that snapshot to recover completed text tasks.
	if stringValue(source["source"]) == "ecommerce-agent" && stringValue(source["ecommerceAgentAdapter"]) == "workbench-v1" {
		for _, key := range []string{"stage", "ecommerceProjectId", "ecommerceDraft", "ecommerceFollowupRequested"} {
			if v, ok := source[key]; ok {
				metadata[key] = v
			}
		}
	}
	return metadata
}

func studioTextBody(req CreateTaskRequest, selected platformintegration.ModelSelection) ([]byte, error) {
	return studioTextBodyWithImages(req, selected, nil)
}

func studioTextBodyWithImages(req CreateTaskRequest, selected platformintegration.ModelSelection, images map[string]string) ([]byte, error) {
	raw, err := json.Marshal(req.Input)
	if err != nil {
		return nil, BadAuthRequest("任务输入无效")
	}
	var input canvasGenerationInput
	if json.Unmarshal(raw, &input) != nil {
		return nil, BadAuthRequest("任务输入无效")
	}
	cfg := input.Config
	if cfg.APIKey != "" || cfg.SecretKey != "" || cfg.BaseURL != "" || len(cfg.Headers) > 0 || cfg.WorkflowID != "" || cfg.RunningHubWalletKey != "" || cfg.RunningHubUploadKey != "" || req.Provider != "" && req.Provider != "platform" || cfg.ChannelID != StudioPlatformChannelID || req.LogicalModelID != "" {
		return nil, BadAuthRequest("Studio 仅支持已发布的平台模型")
	}
	if len(input.ReferenceVideos)+len(input.ReferenceAudios) > 0 || input.Mask != nil || len(input.ReferenceImages) > 0 && len(images) == 0 {
		return nil, NewAppError(501, "文本素材引用尚未接通")
	}
	canonical := canonicalAgentRequest{Messages: validatedTextHistory(input.TextHistory), SystemPrompt: cfg.SystemPrompt, ToolChoice: "auto"}
	canonical.Messages = append(canonical.Messages, map[string]any{"role": "user", "content": req.Prompt})
	if input.AgentRequests != nil {
		if input.AgentRequests.Canonical == nil {
			return nil, BadAuthRequest("Agent 必须提交标准会话意图")
		}
		canonical = *input.AgentRequests.Canonical
		canonical.PassReasoning = true
	} else if len(input.ReferenceImages) > 0 {
		parts := []any{map[string]any{"type": "text", "text": req.Prompt}}
		for _, reference := range input.ReferenceImages {
			parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]any{"url": reference.StorageKey}})
		}
		canonical.Messages[len(canonical.Messages)-1]["content"] = parts
	}
	// Image references are adapted separately; arbitrary external URLs never
	// enter native bodies through canonical conversation content.
	imageCount := 0
	var imagePayloadBytes int64
	requestLimit := int64(32 << 20)
	if selected.ImageInputPolicy != nil {
		requestLimit = min(requestLimit, selected.ImageInputPolicy.MaxRequestBytes)
	}
	for _, message := range canonical.Messages {
		if content, ok := message["content"].([]any); ok {
			for _, value := range content {
				part, _ := value.(map[string]any)
				switch stringValue(part["type"]) {
				case "text":
				case "image_url":
					if selected.ImagePolicyRequired && selected.ImageInputPolicy == nil {
						return nil, BadAuthRequest("平台图片输入限额缺失或无效，请重新读取模型详情")
					}
					image, _ := part["image_url"].(map[string]any)
					pixels := images[stringValue(image["url"])]
					if pixels == "" || stringValue(message["role"]) != "user" {
						return nil, BadAuthRequest("模型图片必须来自本次获准的账号资源")
					}
					imageCount++
					if _, err := studioImageReferences(selected.ImageInputPolicy, selected.TextCapability); err != nil {
						return nil, err
					}
					if selected.TextCapability != nil && imageCount > selected.TextCapability.MaxImages {
						return nil, BadAuthRequest("图片数量超过平台模型声明的限制")
					}
					// Every protocol retains the base64 payload; reject this lower
					// bound before expanding repeated historical images into JSON.
					if _, payload, ok := canonicalAgentDataURL(pixels); ok {
						chunkBytes := int64(len(payload))
						if chunkBytes > requestLimit-imagePayloadBytes {
							return nil, BadAuthRequest("图片内容超过本次模型请求大小限制")
						}
						imagePayloadBytes += chunkBytes
					}
					image["url"] = pixels
				default:
					return nil, BadAuthRequest("文本会话包含不支持的内容块")
				}
			}
		}
	}
	cfg = providerConfig{Model: selected.Name, InterfaceType: studioOACProtocol(selected)}
	bodies, err := expandCanonicalAgentRequest(&canonical, cfg, false)
	if err != nil {
		return nil, BadAuthRequest("文本会话或工具历史无效")
	}
	body := bodies.ChatCompletion
	limitField := "max_tokens"
	switch selected.TextProtocol {
	case platformclient.Responses:
		body = bodies.Responses
		limitField = "max_output_tokens"
	case platformclient.Messages:
		body = bodies.Claude
	}
	limit := input.TextOptions.MaxOutputTokens
	maxOutput := 0
	if selected.TextCapability != nil {
		maxOutput = selected.TextCapability.MaxOutputTokens
	}
	if limit == 0 {
		limit = maxOutput
	}
	if limit < 0 || maxOutput > 0 && limit > maxOutput {
		return nil, BadAuthRequest("文本输出上限无效")
	}
	body["model"], body["stream"] = selected.Name, false
	if limit > 0 {
		body[limitField] = limit
	} else {
		if selected.TextProtocol == platformclient.Messages {
			return nil, BadAuthRequest("该文字协议需要已配置的输出上限")
		}
		delete(body, limitField)
	}
	encoded, err := json.Marshal(body)
	if err == nil && imageCount > 0 {
		var imageBytes int64
		for _, pixels := range images {
			imageBytes += int64(len(pixels))
		}
		if err := studioImageRequestLimit(selected.ImageInputPolicy, imageBytes, int64(len(encoded))); err != nil {
			return nil, err
		}
	}
	return encoded, err
}

func (s *Service) encryptStudioValue(value any) (string, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return s.encryptSettingSecret(string(encoded))
}

func (s *Service) decryptStudioValue(encrypted string, target any) error {
	if !strings.HasPrefix(encrypted, encryptedSettingPrefix) {
		return errors.New("平台执行记录密文无效")
	}
	plain, err := s.decryptSettingSecret(encrypted)
	if err != nil {
		return errors.New("平台执行记录无法解密")
	}
	if err := json.Unmarshal([]byte(plain), target); err != nil {
		return errors.New("平台执行记录无效")
	}
	return nil
}
