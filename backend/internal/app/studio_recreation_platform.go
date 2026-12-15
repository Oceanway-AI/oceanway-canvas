package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"gorm.io/gorm"
	"yingce/backend/internal/canvas"
	"yingce/backend/internal/model"
)

func (j *recreationJob) mediaPath(name string) (string, error) {
	if !filepath.IsLocal(name) || filepath.Base(name) != name || strings.ContainsAny(name, ":/\\") {
		return "", BadAuthRequest("无效的制作文件名")
	}
	return filepath.Join(j.dir, "assets", name), nil
}

func (j *recreationJob) fetch(ctx context.Context, id, name string) (any, error) {
	p, e := j.mediaPath(name)
	if e != nil {
		return nil, e
	}
	r, e := j.s.StudioResource(ctx, j.user.ID, id)
	if e != nil {
		return nil, e
	}
	data, e := j.s.studioVisionOriginal(ctx, j.user.ID, j.s.studioPlatform.Client.CurrentMaterials(j.session), r)
	if e != nil {
		return nil, e
	}
	return map[string]any{"sha256": fmt.Sprintf("%x", sha256.Sum256(data)), "mime": r.MimeType, "kind": r.Kind, "resourceId": id, "version": creationHash("resource:" + id)[:24]}, os.WriteFile(p, data, 0600)
}

func putRecreationParts(ctx context.Context, upload platformclient.UploadSession, data []byte) (*platformclient.UploadComplete, error) {
	size, e := strconv.ParseInt(upload.PartSize, 10, 64)
	if e != nil || size <= 0 || int64(len(upload.Tickets)) != 1+(int64(len(data))-1)/size {
		return nil, errors.New("分片数量不匹配")
	}
	out := &platformclient.UploadComplete{}
	client := OutboundHTTPClient(120 * time.Second)
	for _, ticket := range upload.Tickets {
		_, urlErr := ValidateOutboundURL(ticket.URL)
		if ticket.Method != "PUT" || ticket.PartNumber < 1 || ticket.PartNumber > len(upload.Tickets) || !strings.HasPrefix(ticket.URL, "https://") || urlErr != nil {
			return nil, errors.New("素材分片票据不可用")
		}
		begin := int64(ticket.PartNumber-1) * size
		req, e := http.NewRequestWithContext(ctx, http.MethodPut, ticket.URL, bytes.NewReader(data[begin:min(begin+size, int64(len(data)))]))
		if e != nil {
			return nil, errors.New("无法创建上传请求")
		}
		for k, v := range ticket.Headers {
			req.Header.Set(k, v)
		}
		resp, e := client.Do(req)
		if e != nil {
			return nil, errors.New("上传分片中断")
		}
		resp.Body.Close()
		etag := resp.Header.Get("ETag")
		if resp.StatusCode/100 != 2 || etag == "" {
			return nil, fmt.Errorf("上传分片失败 (HTTP %d)", resp.StatusCode)
		}
		out.Parts = append(out.Parts, platformclient.UploadPart{PartNumber: ticket.PartNumber, ETag: etag})
	}
	return out, nil
}

func (j *recreationJob) upload(ctx context.Context, file string, meta StudioResourceMeta) (any, error) {
	p, e := j.mediaPath(file)
	if e != nil {
		return nil, e
	}
	data, e := os.ReadFile(p)
	if e != nil {
		return nil, e
	}
	mime := http.DetectContentType(data)
	if mime != "video/mp4" && mime != "image/png" && mime != "image/jpeg" {
		return nil, errors.New("制作文件类型无效")
	}
	hash := fmt.Sprintf("%x", sha256.Sum256(data))
	key := "vr-" + creationHash([]any{filepath.Base(j.dir), file, hash, meta})[:48]
	req := StudioUploadRequest{CommandID: key, Filename: file, ContentType: mime, ByteLength: strconv.Itoa(len(data)), SHA256: hash, StudioResourceMeta: meta}
	u, _, e := j.s.StudioCreateUpload(ctx, j.user.ID, j.session, req)
	for count := 0; e == nil && count < 90; count++ {
		if u.Resource != nil {
			return map[string]any{"resourceId": u.Resource.ID, "version": creationHash("resource:" + u.Resource.ID)[:24], "sha256": hash, "mime": mime}, nil
		}
		var parts *platformclient.UploadComplete
		switch u.Upload.State {
		case "awaiting_upload":
			parts, e = putRecreationParts(ctx, u.Upload, data)
			if e != nil {
				return nil, e
			}
		case "verifying", "sealing", "ready":
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Second):
			}
			if u.Upload.State == "ready" {
				u, _, e = j.s.StudioCreateUpload(ctx, j.user.ID, j.session, req)
				continue
			}
		default:
			return nil, fmt.Errorf("上传状态 %s", u.Upload.State)
		}
		u, _, e = j.s.StudioUploadStatus(ctx, j.user.ID, j.session, u.ID, parts)
	}
	if e != nil {
		return nil, e
	}
	return nil, errors.New("素材回执待确认")
}

func (j *recreationJob) bind(raw json.RawMessage) (any, error) {
	var in struct{ Nodes []json.RawMessage }
	if e := json.Unmarshal(raw, &in); e != nil {
		return nil, e
	}
	id := j.canvas()
	var rev int64
	var actions []canvas.CanvasOperation
	existing := map[string]string{}
	project, e := j.s.repo.CanvasProjectForUser(j.user.ID, id)
	if errors.Is(e, gorm.ErrRecordNotFound) {
		actions = append(actions, canvas.CanvasOperation{Type: "create_canvas", ID: id, Patch: map[string]json.RawMessage{"title": json.RawMessage(`"复刻制作 · 工作素材"`), "projectId": json.RawMessage(`""`), "chatSessions": json.RawMessage(`[]`)}})
	} else if e != nil {
		return nil, e
	} else {
		rev = project.Revision
		doc, err := creationDocument(project.PayloadJSON)
		if err != nil {
			return nil, err
		}
		for _, n := range creationMaps(doc["nodes"]) {
			meta, _ := n["metadata"].(map[string]any)
			existing[stringValue(n["id"])] = stringValue(meta["storageKey"])
		}
	}
	for _, node := range in.Nodes {
		var n struct {
			ID       string
			Metadata struct{ StorageKey string }
		}
		if err := json.Unmarshal(node, &n); err != nil {
			return nil, err
		}
		if prev, ok := existing[n.ID]; ok {
			if prev != n.Metadata.StorageKey {
				return nil, creationConflict("已回看的素材版本不一致")
			}
			continue
		}
		actions = append(actions, canvas.CanvasOperation{Type: "create_node", Node: node})
	}
	if len(actions) > 0 {
		_, e = j.s.ApplyUserCanvasOperations(j.user.ID, id, CanvasOperationsRequest{MutationID: "vr-" + creationHash(actions)[:32], BaseRevision: &rev, Operations: actions})
		if e != nil {
			return nil, e
		}
	}
	return id, nil
}

func (j *recreationJob) agentStatus(id string) (any, error) {
	run, e := j.s.repo.CloudAgent(j.user.ID, id)
	if e != nil {
		return nil, e
	}
	if run.CanvasID != j.canvas() {
		return nil, NotFound("制作会话不存在")
	}
	result := map[string]any{"id": id, "status": run.Status, "failure": run.FailureMessage}
	if run.Status != "completed" {
		return result, nil
	}
	state, err := cloudAgentDecode(run)
	if err != nil {
		return nil, err
	}
	result["imageLimit"] = state.imageObservationLimit()
	result["observations"] = state.ImageViews
	for _, msg := range run.Transcript {
		var m struct {
			Role    string
			Content string
		}
		if json.Unmarshal([]byte(msg.MessageJSON), &m) == nil && m.Role == "assistant" && m.Content != "" {
			result["answer"] = m.Content
		}
	}
	var events []map[string]any
	seq := 0
	for {
		records, e := j.s.repo.CloudAgentEventRecords(j.user.ID, id, seq, 100)
		if e != nil {
			return nil, e
		}
		for _, r := range records {
			seq = r.Sequence
			var ev CloudAgentEvent
			if err := json.Unmarshal([]byte(r.EventJSON), &ev); err != nil {
				return nil, err
			}
			if ev.Type == "tool_completed" && ev.Payload["toolName"] == "hypit_direct" {
				events = append(events, ev.Payload)
			}
		}
		if len(records) < 100 {
			break
		}
	}
	result["directions"] = events
	return result, nil
}

func (j *recreationJob) catalog(ctx context.Context, name, kind string) (any, error) {
	if !(kind == "video" && name == j.state.activeVideo(j.input.Video) || kind == "image" && name == j.input.Image) {
		return nil, BadAuthRequest("复刻模型不符")
	}
	q := platformclient.ModelSummaryQuery{ModelType: kind, Query: name, Limit: 50}
	page, e := j.s.studioPlatform.Client.ModelSummaries(ctx, j.session, q)
	if e != nil {
		return nil, studioCatalogError(e)
	}
	for _, m := range page.Data.Items {
		if m.ModelName != name {
			continue
		}
		item, _, err := j.s.StudioModelCatalogDetail(ctx, j.session, studioSummaryDetailQuery(m, ""), j.user)
		if err != nil {
			return nil, err
		}
		return item.Platform, nil
	}
	return nil, BadAuthRequest("未找到已选模型 " + name)
}

// Use the same scope, estimate, preview receipt and immutable command as
// regular Studio tasks. Check the ledger before quoting or submitting.
func (j *recreationJob) task(ctx context.Context, raw json.RawMessage, submit bool) (any, error) {
	var req CreateTaskRequest
	if e := json.Unmarshal(raw, &req); e != nil {
		return nil, e
	}
	if !strings.HasPrefix(req.CommandID, "hypit_") || !studioMaterialID.MatchString(req.CommandID) {
		return nil, BadAuthRequest("无效的生成命令")
	}
	uid, s := j.user.ID, j.s
	t, err := s.Task(uid, studioTaskID(uid, req.CommandID))
	if errors.Is(err, gorm.ErrRecordNotFound) && submit {
		if req.Platform == nil || !(req.Type == "canvas_image" && req.Model == j.input.Image || req.Type == "canvas_video" && req.Model == j.state.activeVideo(j.input.Video)) {
			return nil, BadAuthRequest("制作单型号不符")
		}
		opt := req.Platform
		scope := studioCatalogScopeFor(uid, j.session, j.user.PlatformSessionID)
		selection, e := s.studioSelectTaskModel(ctx, uid, j.session, req, &platformclient.Response{Header: make(http.Header)}, scope)
		if e != nil {
			return nil, e
		}
		if selection.GenerationV1 {
			price, _, e := s.StudioEstimateMediaPrice(ctx, uid, j.session, req, j.user.PlatformSessionID)
			if e != nil {
				return nil, e
			}
			if price.Points == nil || !studioValidDecimal(*price.Points) {
				return nil, errors.New("无法估价：" + price.State)
			}
			opt.WalletMaxPoints = *price.Points
		} else {
			quote, _, e := s.StudioPreviewTask(ctx, uid, j.session, req, j.user.PlatformSessionID)
			if e != nil {
				return nil, e
			}
			opt.WalletMaxPoints = quote.WalletPoints
			bound, _, e := s.StudioPreviewTask(ctx, uid, j.session, req, j.user.PlatformSessionID)
			if e != nil {
				return nil, e
			}
			opt.PreviewUserID, opt.PreviewBinding = bound.PreviewUserID, bound.PreviewBinding
		}
		t, _, err = s.StudioCreateTask(ctx, uid, j.session, req, j.user.PlatformSessionID)
	}
	if err != nil {
		return nil, err
	}
	if !submit {
		t, _, err = s.StudioReadGeneration(ctx, t, j.session)
		if err != nil {
			return nil, err
		}
	}
	if t.ID != studioTaskID(uid, req.CommandID) {
		return nil, creationConflict("生成命令与原任务不符")
	}
	result := map[string]any{"id": t.ID, "commandId": req.CommandID, "status": t.Status, "stage": t.Stage, "error": t.Error, "model": t.Model, "resultJson": t.ResultJSON, "platformBilling": t.PlatformBilling}
	if !submit {
		result["promptDigest"] = fmt.Sprintf("%x", sha256.Sum256([]byte(t.Prompt)))
	}
	if !submit && t.Status == model.TaskStatusFailed && t.Diagnostic != nil && t.Diagnostic.Phase == "result_capture" {
		result["capture"] = j.captureDisposition(ctx, t)
	}
	return result, nil
}

func (j *recreationJob) resumedCapture(id string) bool {
	r := j.resumed
	if id == "" || r == nil || r.ID != j.input.CommandID || r.Status != "failed" || len(r.VideoFailed)+len(r.RetryAudio) != 0 {
		return false
	}
	if len(r.CaptureFailed) > 0 {
		return slices.Contains(r.CaptureFailed, id)
	}
	// Pre-index workers recorded the first failed task after the Build ID.
	// This identifies the item only. Both receipts still have to qualify.
	fields := strings.Fields(r.Detail)
	return len(fields) >= 3 && fields[0] == "生成未完成" && strings.HasPrefix(fields[1], "bld_") && fields[2] == id
}

func recreationCaptureReleased(t *model.Task) bool {
	d := t.Diagnostic
	if t.Provider != "platform" || t.Status != model.TaskStatusFailed || t.PlatformGenerationRequest == "" ||
		t.ProviderRequestID == "" || t.PlatformProjectionPending || t.MediaRecoveryJSON != "" ||
		(t.Type != "canvas_image" && t.Type != "canvas_video") || d == nil || d.DiagnosticID != t.ID ||
		d.Phase != "result_capture" || d.Code != "result_capture_failed" || d.Category != "platform" ||
		!d.TaskSubmitted || d.SubmissionOutcome != "submitted" || d.RecoveryAction != "none" || d.RecoveryAvailability != "unavailable" {
		return false
	}
	var receipt struct {
		ExecutionState, FundsState, SettledPoints string
		Images, Outputs                           []json.RawMessage
		Video                                     *json.RawMessage
	}
	return json.Unmarshal([]byte(t.ResultJSON), &receipt) == nil && receipt.ExecutionState == "failed" &&
		receipt.FundsState == "released" && (receipt.SettledPoints == "" || receipt.SettledPoints == "0") &&
		receipt.Outputs != nil && len(receipt.Outputs)+len(receipt.Images) == 0 && receipt.Video == nil
}

func sameLostCapture(t *model.Task, g platformclient.MediaGeneration) bool {
	f := g.Error
	return g.RequestID == t.PlatformGenerationRequest && g.TaskID == t.ProviderRequestID && g.Revision >= t.PlatformRevision &&
		g.ExecutionState == "failed" && g.FundsState == "released" && (g.SettledPoints == "" || g.SettledPoints == "0") &&
		len(g.Outputs) == 0 && g.FinalWalletConsent == nil && f != nil && f.Stage == "result_capture" &&
		f.Code == "result_capture_failed" && f.Category == "platform" && f.Recovery.Action == "none" && f.Recovery.Availability == "unavailable"
}

// StudioReadGeneration returns cached terminal tasks. Query the original
// Platform request again before permitting a replacement, without reopening it.
func (j *recreationJob) captureDisposition(ctx context.Context, t *model.Task) string {
	if !recreationCaptureReleased(t) {
		return "blocked"
	}
	if !j.resumedCapture(t.ID) {
		return "confirm"
	}
	ctx, err := j.s.taskSiteContext(ctx, t)
	if err != nil {
		return "blocked"
	}
	auth, err := j.s.studioGenerationAuth(t, j.session)
	if err != nil {
		return "blocked"
	}
	call, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	receipt, err := j.s.studioGateway(ctx).Client.GetMediaGeneration(call, auth, t.PlatformGenerationRequest)
	if err != nil || !sameLostCapture(t, receipt) {
		return "blocked"
	}
	return "approved"
}
