package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"yingce/backend/internal/platformintegration"
	"yingce/backend/internal/service"
)

// Agent orchestration is durable; the browser stream never drives execution.
func RegisterAgentRoutes(r *gin.RouterGroup, svc *service.Service) {
	r.GET("/agent/capabilities", func(c *gin.Context) {
		if _, err := currentUser(c, svc); err != nil {
			failService(c, err)
			return
		}
		capabilities := service.CloudAgentCapabilitySetInfo()
		if svc.UsesPlatformIdentity() {
			ok(c, gin.H{"version": 2, "permissionModes": []string{"read_only", "request_approval", "auto"}, "contextScopes": []string{"canvas"}, "skills": true, "writeTools": true, "billing": "platform", "maxHistoryPairs": 10, "maxHistoryBytes": 64000, "maxSteps": 64, "tools": service.StudioAgentSupportedToolNames(), "capabilitySetVersion": capabilities.Version, "capabilitySetHash": capabilities.Hash, "nodeTypes": capabilities.Nodes})
			return
		}
		ok(c, gin.H{"version": 2, "permissionModes": []string{"read_only", "request_approval", "auto"}, "contextScopes": []string{"canvas"}, "skills": true, "writeTools": true, "billing": "fixed_request", "maxHistoryPairs": 10, "maxHistoryBytes": 64000, "maxSteps": 0, "tools": service.CloudAgentSupportedToolNames(), "capabilitySetVersion": capabilities.Version, "capabilitySetHash": capabilities.Hash, "nodeTypes": capabilities.Nodes})
	})
	// Skill usage is derived from the caller's own journal receipts, so it stays
	// read-only and never exposes another user's runs.
	r.GET("/agent/skills/usage", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		view, err := svc.CloudAgentSkillUsage(user.ID)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, view)
	})
	r.GET("/agent/conversations", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		limit, err := agentConversationLimit(c)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		page, err := svc.CloudAgentConversations(user.ID, c.Query("canvasId"), c.Query("before"), limit)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, page)
	})
	r.GET("/agent/conversations/:id", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		summary, err := svc.CloudAgentConversationSummaryByID(user.ID, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, summary)
	})
	r.GET("/agent/conversations/:id/runs", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		limit, err := agentConversationLimit(c)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		page, err := svc.CloudAgentConversationRuns(user.ID, c.Param("id"), c.Query("after"), limit)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, page)
	})
	// Profiles are durable preference data, not an authorization surface. The
	// service validates scope ownership and the compiler injects the effective
	// layers only after the code-level policy has been fixed.
	r.GET("/agent/profile", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		scope := strings.TrimSpace(c.Query("scope"))
		projectID := strings.TrimSpace(c.Query("projectId"))
		canvasID := strings.TrimSpace(c.Query("canvasId"))
		if scope == "" {
			switch {
			case canvasID != "":
				scope = "canvas"
			case projectID != "":
				scope = "project"
			default:
				scope = "user"
			}
		}
		switch scope {
		case "user":
			if projectID != "" || canvasID != "" {
				fail(c, http.StatusBadRequest, errors.New("用户偏好不能带项目或画布 ID"))
				return
			}
		case "project":
			if projectID == "" || canvasID != "" {
				fail(c, http.StatusBadRequest, errors.New("项目偏好需要 projectId，且不能带 canvasId"))
				return
			}
		case "canvas":
			if canvasID == "" {
				fail(c, http.StatusBadRequest, errors.New("画布偏好需要 canvasId"))
				return
			}
		default:
			fail(c, http.StatusBadRequest, errors.New("无效的 Agent 偏好作用域"))
			return
		}
		view, err := svc.CloudAgentProfileForScope(user.ID, projectID, canvasID)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, view)
	})
	r.PATCH("/agent/profile", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
		var req service.AgentProfileRequest
		decoder := json.NewDecoder(c.Request.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		if err := decoder.Decode(&struct{}{}); err != io.EOF {
			fail(c, http.StatusBadRequest, errors.New("请求必须只包含一个 JSON 对象"))
			return
		}
		if !authorizeSuiteCanvasWrite(c, svc, user, req.CanvasID) {
			return
		}
		view, err := svc.UpdateCloudAgentProfile(user.ID, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, view)
	})
	create := func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		policy, available := loadRuntimePolicy(c, svc)
		if !available || !enforceRateLimit(c, "tasks:"+user.ID, policy.Request.TaskCreatePerMinute, time.Minute) {
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 128<<10)
		var req service.CloudAgentRequest
		decoder := json.NewDecoder(c.Request.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		if err := decoder.Decode(&struct{}{}); err != io.EOF {
			fail(c, http.StatusBadRequest, errors.New("请求必须只包含一个 JSON 对象"))
			return
		}
		if !authorizeSuiteCanvasWrite(c, svc, user, req.CanvasID) {
			return
		}
		var run *service.CloudAgentRun
		if svc.UsesPlatformIdentity() {
			view, response, createErr := svc.CreateStudioCloudAgentRun(c.Request.Context(), user.ID, platformintegration.Session(c.Request), req, c.Param("id"))
			if response != nil {
				response.AppendCookies(c.Writer.Header())
			}
			run, err = view, createErr
		} else {
			run, err = svc.CreateCloudAgentRun(user.ID, req, c.Param("id"))
		}
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"run": run})
	}
	r.POST("/agent/runs", create)
	// Each additional message starts a new immutable turn and returns its ID.
	r.POST("/agent/runs/:id/messages", create)
	r.POST("/agent/runs/:id/interjections", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		policy, available := loadRuntimePolicy(c, svc)
		if !available || !enforceRateLimit(c, "tasks:"+user.ID, policy.Request.TaskCreatePerMinute, time.Minute) {
			return
		}
		if _, err = svc.CloudAgentRun(user.ID, c.Param("id")); err != nil {
			failService(c, err)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
		var req struct {
			Text      string `json:"text"`
			MessageID string `json:"messageId"`
		}
		decoder := json.NewDecoder(c.Request.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		if req.Text != "" && (!utf8.ValidString(req.Text) || utf8.RuneCountInString(req.Text) > 4000 || strings.ContainsRune(req.Text, 0)) {
			fail(c, http.StatusBadRequest, errors.New("text 无效"))
			return
		}
		if req.MessageID != "" && (!utf8.ValidString(req.MessageID) || utf8.RuneCountInString(req.MessageID) > 160) {
			fail(c, http.StatusBadRequest, errors.New("messageId 无效"))
			return
		}
		if err := decoder.Decode(&struct{}{}); err != io.EOF {
			fail(c, http.StatusBadRequest, errors.New("请求必须只包含一个 JSON 对象"))
			return
		}
		pending, err := svc.InterjectCloudAgent(user.ID, c.Param("id"), req.MessageID, req.Text)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"accepted": true, "pending": pending})
	})
	// 撤回尚未送达的插话；只改待送队列，不停止本轮，也不取消已提交的生成任务。
	r.DELETE("/agent/runs/:id/interjections/:messageId", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		if err := svc.WithdrawCloudAgentInterjection(user.ID, c.Param("id"), c.Param("messageId")); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"withdrawn": true})
	})
	r.GET("/agent/runs/:id", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		// 运行详情只返回一页事件，分页参数越界或非法一律拒绝：静默夹取会让客户端
		// 以为拿到的是它请求的那一页，从而把缺口当成"没有更多记录"。
		options, err := agentRunViewOptions(c)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		run, err := svc.CloudAgentRun(user.ID, c.Param("id"), options)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"run": run})
	})
	r.POST("/agent/runs/:id/cancel", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		if err = svc.CancelCloudAgent(c.Request.Context(), user.ID, c.Param("id")); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"accepted": true})
	})
	r.POST("/agent/runs/:id/undo", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
		var req struct {
			StepID               string `json:"stepId"`
			ExpectedSnapshotHash string `json:"expectedSnapshotHash"`
			Reason               string `json:"reason"`
		}
		decoder := json.NewDecoder(c.Request.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		if req.StepID != "" && (!utf8.ValidString(req.StepID) || strings.TrimSpace(req.StepID) != req.StepID || utf8.RuneCountInString(req.StepID) > 160) {
			fail(c, http.StatusBadRequest, errors.New("stepId 无效"))
			return
		}
		if req.Reason != "" && (!utf8.ValidString(req.Reason) || utf8.RuneCountInString(req.Reason) > 2000 || strings.ContainsAny(req.Reason, "\x00\r\n")) {
			fail(c, http.StatusBadRequest, errors.New("reason 无效"))
			return
		}
		if err := decoder.Decode(&struct{}{}); err != io.EOF {
			fail(c, http.StatusBadRequest, errors.New("请求必须只包含一个 JSON 对象"))
			return
		}
		result, err := svc.UndoCloudAgentCanvas(user.ID, c.Param("id"), req.StepID, req.ExpectedSnapshotHash, req.Reason)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
	r.POST("/agent/runs/:id/approvals/:approvalId/quote", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		if !svc.UsesPlatformIdentity() {
			failService(c, service.NewAppError(501, "平台报价暂不可用"))
			return
		}
		var input struct {
			BillingMode     string  `json:"billingMode"`
			WalletMaxPoints *string `json:"walletMaxPoints"`
		}
		if err := c.ShouldBindJSON(&input); err != nil {
			failService(c, service.NewAppError(400, "报价请求格式无效"))
			return
		}
		if input.WalletMaxPoints != nil || (input.BillingMode != "" && input.BillingMode != "actual_usage") {
			failService(c, service.NewAppError(409, "计费方式已更新，请刷新页面后重新获取报价"))
			return
		}
		quote, response, err := svc.QuoteStudioAgentMedia(c.Request.Context(), user.ID, platformintegration.Session(c.Request), c.Param("id"), c.Param("approvalId"), input.BillingMode == "actual_usage")
		if response != nil {
			response.AppendCookies(c.Writer.Header())
		}
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, quote)
	})
	r.POST("/agent/runs/:id/execution-mode", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		if !svc.UsesPlatformIdentity() {
			failService(c, service.NewAppError(501, "当前服务不支持切换运行权限"))
			return
		}
		var req struct {
			From string `json:"from"`
			Mode string `json:"mode"`
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024)
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		if err := svc.SetStudioAgentMode(user.ID, c.Param("id"), req.From, req.Mode); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"accepted": true})
	})
	r.POST("/agent/runs/:id/approvals/:approvalId/decision", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		if _, err = svc.CloudAgentRun(user.ID, c.Param("id")); err != nil {
			failService(c, err)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
		var req struct {
			Decision      string                           `json:"decision"`
			Reason        string                           `json:"reason"`
			QuoteID       string                           `json:"quoteId,omitempty"`
			EnableAuto    bool                             `json:"enableAuto,omitempty"`
			MediaSettings *service.CloudAgentMediaSettings `json:"mediaSettings,omitempty"`
		}
		decoder := json.NewDecoder(c.Request.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		if req.Decision != "approve" && req.Decision != "reject" {
			fail(c, http.StatusBadRequest, errors.New("decision 无效"))
			return
		}
		if req.Reason != "" && (!utf8.ValidString(req.Reason) || utf8.RuneCountInString(req.Reason) > 2000 || strings.ContainsAny(req.Reason, "\x00\r\n")) {
			fail(c, http.StatusBadRequest, errors.New("reason 无效"))
			return
		}
		if err := decoder.Decode(&struct{}{}); err != io.EOF {
			fail(c, http.StatusBadRequest, errors.New("请求必须只包含一个 JSON 对象"))
			return
		}
		if svc.UsesPlatformIdentity() {
			err = svc.DecideStudioAgentMedia(user.ID, c.Param("id"), c.Param("approvalId"), req.Decision, req.Reason, req.QuoteID, req.MediaSettings, req.EnableAuto)
		} else {
			err = svc.DecideCloudAgentApproval(user.ID, c.Param("id"), c.Param("approvalId"), req.Decision, req.Reason, req.MediaSettings)
		}
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"accepted": true})
	})
	r.GET("/agent/runs/:id/events", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		// 游标就是事件 seq：先解析它，才能只把 after 之后的增量交给视图，
		// 断线重连不必重新载入前面已经发过的事件。
		after, err := taskTextEventCursor(c)
		if err != nil {
			fail(c, 400, err)
			return
		}
		options := service.CloudAgentRunViewOptions{SinceSeq: int(after), EventStream: true, FromStart: c.GetHeader("Last-Event-ID") != ""}
		run, err := svc.CloudAgentRun(user.ID, c.Param("id"), options)
		if err != nil {
			failService(c, err)
			return
		}
		c.Header("Content-Type", "text/event-stream")
		c.Header("Cache-Control", "no-cache")
		c.Header("X-Accel-Buffering", "no")
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		revision := run.Revision
		lastWrite := time.Now()
		nextSessionCheck := time.Now().Add(15 * time.Second)
		for {
			if !time.Now().Before(nextSessionCheck) {
				if err := revalidateCanvasSession(c.Request.Context(), c, svc, user.ID); err != nil {
					return
				}
				nextSessionCheck = time.Now().Add(15 * time.Second)
			}
			if err != nil {
				c.SSEvent("error", gin.H{"message": "Agent 状态读取失败"})
				c.Writer.Flush()
				return
			}
			if run != nil {
				if c.Request.Context().Err() != nil {
					return
				}
				for _, event := range run.Events {
					if int64(event.Seq) > after {
						writeAgentSSE(c, "agent_event", int64(event.Seq), event)
						after = int64(event.Seq)
					}
				}
				options.SinceSeq, options.FromStart = int(after), true
				if after < int64(run.EventCount) {
					run, err = svc.CloudAgentRun(user.ID, c.Param("id"), options)
					continue
				}
				// A cleanup or new revision can commit while the page is in flight.
				newer, readErr := svc.CloudAgentRunIfChanged(user.ID, c.Param("id"), run.Revision, options)
				if readErr != nil || newer != nil {
					run, err = newer, readErr
					continue
				}
				// Snapshots are state observations, not replayable Agent events; they
				// intentionally have no SSE id and therefore never advance the cursor.
				snapshot := *run
				snapshot.Events = nil // Events were sent once above, never in every snapshot too.
				terminal := run.Status == "completed" || run.Status == "failed" || run.Status == "cancelled" || run.Status == "rejected"
				writeAgentSSE(c, "run_snapshot", 0, &snapshot)
				lastWrite = time.Now()
				revision = run.Revision
				if terminal && !run.CleanupPending {
					return
				}
			}
			if time.Since(lastWrite) >= 15*time.Second {
				_, _ = fmt.Fprint(c.Writer, ": heartbeat\n\n")
				c.Writer.Flush()
				lastWrite = time.Now()
			}
			select {
			case <-c.Request.Context().Done():
				return
			case <-ticker.C:
				run, err = svc.CloudAgentRunIfChanged(user.ID, c.Param("id"), revision, options)
			}
		}
	})
}

func writeAgentSSE(c *gin.Context, event string, id int64, value any) {
	data, err := json.Marshal(value)
	if err != nil {
		return
	}
	if id > 0 {
		_, _ = fmt.Fprintf(c.Writer, "id: %d\n", id)
	}
	_, _ = fmt.Fprintf(c.Writer, "event: %s\ndata: %s\n\n", event, data)
	c.Writer.Flush()
}

// agentRunEventQueryLimit 是 eventLimit 允许的最大值，与 app 侧的增量上限一致：
// 请求更大的页没有意义（单次响应体积），直接拒绝比静默截断更容易被发现。
const agentRunEventQueryLimit = 500

func agentConversationLimit(c *gin.Context) (int, error) {
	raw, present := c.GetQuery("limit")
	if !present {
		return 100, nil
	}
	limit, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || limit < 1 || limit > 100 {
		return 0, errors.New("limit 必须是 1–100 之间的整数")
	}
	return limit, nil
}

func agentRunViewOptions(c *gin.Context) (service.CloudAgentRunViewOptions, error) {
	options := service.CloudAgentRunViewOptions{}
	if raw := strings.TrimSpace(c.Query("fromStart")); raw != "" {
		value, err := strconv.ParseBool(raw)
		if err != nil {
			return options, errors.New("fromStart 必须是布尔值")
		}
		options.FromStart = value
	}
	for _, item := range []struct {
		name  string
		value *int
		min   int
		max   int
	}{
		{name: "sinceSeq", value: &options.SinceSeq, min: 0, max: math.MaxInt32},
		{name: "eventLimit", value: &options.EventLimit, min: 1, max: agentRunEventQueryLimit},
	} {
		raw := strings.TrimSpace(c.Query(item.name))
		if raw == "" {
			continue
		}
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < item.min || parsed > item.max {
			return options, fmt.Errorf("%s 必须是 %d–%d 之间的整数", item.name, item.min, item.max)
		}
		*item.value = parsed
	}
	return options, nil
}
