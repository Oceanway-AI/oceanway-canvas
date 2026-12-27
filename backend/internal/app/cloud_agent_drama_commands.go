package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// Rehydrate authority from the admitted run, never from tool arguments. The
// original project budget is checked again by the shared command and worker.
func (s *Service) dramaAgentCommandContext(owner string, state *cloudAgentRuntime) (context.Context, string, error) {
	if !s.UsesPlatformIdentity() || state.Request.PermissionMode == "read_only" || state.RuntimeRunID == "" {
		return nil, "", Forbidden("本轮未授权修改作品")
	}
	task, admitted, err := s.cloudAgentTask(owner, state.RuntimeRunID)
	if err != nil {
		return nil, "", err
	}
	if cloudAgentTaskTerminal(task.Status) {
		return nil, "", Forbidden("本轮已结束，不能继续修改作品")
	}
	if agentPageContextKey(admitted.Request.PageContext) != agentPageContextKey(state.Request.PageContext) || admitted.Request.PermissionMode != state.Request.PermissionMode {
		return nil, "", Forbidden("本轮作品目标或权限不一致")
	}
	scope := admitted.Request.DramaCommandScope
	if scope == nil || scope.Owner != owner || scope.Product != "drama" {
		return nil, "", Forbidden("缺少本轮正式 Drama 身份")
	}
	projectID, _, err := cloudAgentDramaTarget(s.repo, owner, admitted.Request)
	if err != nil {
		return nil, "", err
	}
	if _, _, err = s.dramaForUser(owner, projectID); err != nil {
		return nil, "", err
	}
	ctx, err := s.taskSiteContext(context.Background(), task)
	if err != nil {
		return nil, "", err
	}
	return context.WithValue(ctx, dramaAgentCommandScopeKey{}, *scope), projectID, nil
}

func dramaAgentCommandID(state *cloudAgentRuntime, call cloudAgentCall) string {
	return fmt.Sprintf("agent-%x", sha256.Sum256([]byte(state.RuntimeRunID+"/"+call.ID+"/"+call.Function.Arguments)))
}

func cloudAgentHandleDramaProduce(_ *repository.Repository, owner string, state *cloudAgentRuntime, call cloudAgentCall, services ...*Service) (any, error) {
	if len(services) == 0 {
		return nil, BadAuthRequest("作品服务不可用")
	}
	s := services[0]
	var input struct {
		Action                     string                `json:"action"`
		EpisodeIDs                 []string              `json:"episodeIds"`
		ExpectedProductionRevision *int64                `json:"expectedProductionRevision"`
		ExpectedEpisodes           []DramaEpisodeVersion `json:"expectedEpisodes"`
		RetryScope                 string                `json:"retryScope,omitempty"`
	}
	if err := decodeCloudAgentJSONObject(call.Function.Arguments, &input); err != nil {
		return nil, cloudAgentJSONArgumentError(err)
	}
	ctx, projectID, err := s.dramaAgentCommandContext(owner, state)
	if err != nil {
		return nil, err
	}
	if input.Action == "step" {
		return s.SetStudioDramaModeCommand(ctx, platformclient.SessionContext{}, owner, projectID, SetDramaModeCommandRequest{CommandID: dramaAgentCommandID(state, call), ExpectedProductionRevision: input.ExpectedProductionRevision, Mode: DramaMediaManual, DispatchPolicy: DramaDispatchSelectedOnly})
	}
	if !s.StudioNativePaidEnabled() {
		return nil, Forbidden("当前环境未开放制作执行")
	}
	if input.Action != "assets" && input.Action != "storyboards" && input.Action != "videos" && input.Action != "auto" && input.Action != "retry_failed" {
		return nil, BadAuthRequest("请选择资产、分镜与提示词、视频或制作模式")
	}
	// A project-bound Agent must spend the same pool that admitted its own run.
	root, err := s.repo.StudioExecution(owner, state.RuntimeRunID)
	if err != nil || root.DramaProjectID != projectID {
		return nil, dramaCanvasBudgetUnavailable()
	}
	if input.Action == "retry_failed" {
		req := RetryFailedDramaCommandRequest{CommandID: dramaAgentCommandID(state, call), ExpectedProductionRevision: input.ExpectedProductionRevision, Scope: input.RetryScope, DispatchPolicy: DramaDispatchSelectedOnly}
		preview, err := s.PreviewStudioDramaAction(ctx, platformclient.SessionContext{}, owner, projectID, retryCommandPreviewRequest(req))
		if err != nil {
			return nil, err
		}
		req.PreviewID = preview.PreviewID
		return s.RetryFailedStudioDramaCommand(ctx, platformclient.SessionContext{}, owner, projectID, req)
	}
	target := input.Action
	if target == "videos" {
		target = "episodes"
	}
	req := ReleaseDramaMediaCommandRequest{CommandID: dramaAgentCommandID(state, call), ReleaseDramaMediaRequest: ReleaseDramaMediaRequest{Target: target, EpisodeIDs: input.EpisodeIDs}, ExpectedEpisodes: input.ExpectedEpisodes, ExpectedProductionRevision: input.ExpectedProductionRevision, DispatchPolicy: DramaDispatchSelectedOnly}
	if target == "auto" {
		return s.SetStudioDramaModeCommand(ctx, platformclient.SessionContext{}, owner, projectID, SetDramaModeCommandRequest{
			CommandID: req.CommandID, ExpectedProductionRevision: req.ExpectedProductionRevision,
			DispatchPolicy: DramaDispatchSelectedOnly, Mode: DramaMediaAuto, EpisodeIDs: input.EpisodeIDs, ExpectedEpisodes: input.ExpectedEpisodes,
		})
	}
	operation := "media.release"
	return s.applyStudioDramaProductionCommand(ctx, platformclient.SessionContext{}, owner, projectID, req.CommandID, operation, projectID, input, req.ExpectedProductionRevision, func(repo *repository.Repository, p *model.DramaProduction, budget *model.StudioExecution, scope dramaCommandScope) (dramaProductionCommandResult, error) {
		result := dramaProductionCommandResult{Target: target, EpisodeIDs: input.EpisodeIDs, DispatchPolicy: DramaDispatchSelectedOnly, JobIDs: []string{}}
		if err := s.requireDramaCommandBudget(budget, scope, p); err != nil {
			return result, err
		}
		ids, _, err := prepareDramaReleaseTargets(repo, p, req)
		if err != nil {
			return result, err
		}
		plan, err := prepareDramaReleasedScope(repo, p, ids, dramaReleaseOptions{AssetsOnly: target == "assets", StoryboardsOnly: target == "storyboards", Paused: true, RetryFailed: true})
		if err != nil {
			return result, err
		}
		result.changed = plan.changed()
		result.JobIDs, _, err = applyDramaReleasedScope(repo, p, plan)
		return result, err
	})
}

type cloudAgentDramaEditInput struct {
	Kind      string          `json:"kind"`
	ID        string          `json:"id"`
	EpisodeID string          `json:"episodeId"`
	Index     *int            `json:"index"`
	Patch     json.RawMessage `json:"patch"`
	fields    DramaSavePreviewInput
	episode   UpdateDramaEpisodeRequest
}

func parseCloudAgentDramaEdit(call cloudAgentCall) (cloudAgentDramaEditInput, error) {
	var in cloudAgentDramaEditInput
	if err := decodeCloudAgentJSONObject(call.Function.Arguments, &in); err != nil {
		return in, cloudAgentJSONArgumentError(err)
	}
	var dst any
	switch in.Kind {
	case "chapter":
		in.fields.Chapter = &UpdateDramaChapterRequest{}
		dst = in.fields.Chapter
	case "episode":
		dst = &in.episode
	case "cast":
		in.fields.Cast = &UpdateDramaCastRequest{}
		dst = in.fields.Cast
	case "shot":
		in.fields.Shot = &UpdateDramaShotRequest{}
		dst = in.fields.Shot
	case "segment":
		in.fields.Segment = &UpdateDramaSegmentRequest{}
		dst = in.fields.Segment
	default:
		return in, BadAuthRequest("不支持的作品编辑对象")
	}
	if err := decodeCloudAgentJSONObject(string(in.Patch), dst); err != nil {
		return in, cloudAgentJSONArgumentError(err)
	}
	if in.Kind == "segment" {
		if strings.TrimSpace(in.EpisodeID) == "" || in.Index == nil || *in.Index < 0 || in.fields.Segment.ExpectedSegmentID == "" {
			return in, BadAuthRequest("请提供分集、段序号和原片段 ID")
		}
		if in.fields.Segment.CandidateJobID != "" {
			return in, BadAuthRequest("文字编辑不触发重生成或替换版本")
		}
	} else if strings.TrimSpace(in.ID) == "" {
		return in, BadAuthRequest("请提供作品编辑对象 ID")
	}
	if shot := in.fields.Shot; shot != nil {
		if shot.ExpectedEpisodeRevision == nil || shot.ExpectedSegmentRevision == nil || shot.ExpectedSegmentID == "" {
			return in, BadAuthRequest("请提供原分集和片段版本")
		}
	} else {
		var version struct {
			Revision *int64 `json:"expectedRevision"`
		}
		if err := json.Unmarshal(in.Patch, &version); err != nil || version.Revision == nil || *version.Revision < 0 {
			return in, BadAuthRequest("请提供原对象版本")
		}
	}
	return in, nil
}

// The approval card describes the frozen call only. Ownership, revision and
// business rules are checked again by the domain command at execution.
func cloudAgentPreviewDramaEdit(_ *repository.Repository, _, _ string, call cloudAgentCall) (cloudAgentApprovalPreview, error) {
	in, err := parseCloudAgentDramaEdit(call)
	if err != nil {
		return cloudAgentApprovalPreview{}, err
	}
	var changes map[string]json.RawMessage
	if err := json.Unmarshal(in.Patch, &changes); err != nil {
		return cloudAgentApprovalPreview{}, cloudAgentJSONArgumentError(err)
	}
	target := in.ID
	if in.Kind == "segment" {
		target = fmt.Sprintf("%s / 第 %d 段", in.EpisodeID, *in.Index+1)
	}
	names := map[string]string{"cast": "资产", "episode": "分集", "chapter": "原文章节", "shot": "镜头", "segment": "剧情段"}
	item := cloudAgentApprovalPreviewItem{Operation: "drama_edit", NodeID: target, NodeTitle: names[in.Kind], Summary: "修改" + names[in.Kind] + " " + truncateRunes(target, 96)}
	for key := range changes {
		switch key {
		case "expectedRevision", "expectedEpisodeRevision", "expectedSegmentRevision", "expectedSegmentId":
			continue
		}
		item.Fields = append(item.Fields, key)
	}
	if len(item.Fields) == 0 {
		return cloudAgentApprovalPreview{}, BadAuthRequest("请提供要修改的字段")
	}
	sort.Strings(item.Fields)
	for _, key := range item.Fields {
		item.Details = append(item.Details, key+" → "+truncateRunes(string(changes[key]), 160))
	}
	return cloudAgentApprovalPreview{Kind: "canvas_mutation", Title: "确认修改短剧作品", Description: "保存到当前作品，制作页和画布同步显示。此次修改不会提交生成任务。", Items: []cloudAgentApprovalPreviewItem{item}}, nil
}

func cloudAgentHandleDramaEdit(s *Service, owner string, state *cloudAgentRuntime, call cloudAgentCall) (any, error) {
	input, err := parseCloudAgentDramaEdit(call)
	if err != nil {
		return nil, err
	}
	ctx, projectID, err := s.dramaAgentCommandContext(owner, state)
	if err != nil {
		return nil, err
	}
	commandID := dramaAgentCommandID(state, call)
	if row, err := s.repo.DramaCommand(owner, "drama", commandID); err == nil {
		if row.ProjectID != projectID {
			return nil, Forbidden("原命令不属于本作品")
		}
		return dramaEditCommandView(row, true)
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	session := platformclient.SessionContext{}
	preview := func(kind string, target DramaActionTarget, fields DramaSavePreviewInput) (string, error) {
		view, err := s.PreviewStudioDramaAction(ctx, session, owner, projectID, saveActionRequest(kind, target, fields))
		if err != nil {
			return "", err
		}
		if !view.Allowed || view.PreviewID == "" {
			return "", BadAuthRequest("当前内容不能保存，请重新读取对象")
		}
		return view.PreviewID, nil
	}
	switch input.Kind {
	case "cast":
		fields := *input.fields.Cast
		id, err := preview("cast.edit", DramaActionTarget{CastID: input.ID}, DramaSavePreviewInput{Cast: &fields})
		if err != nil {
			return nil, err
		}
		return s.UpdateStudioDramaCastCommand(ctx, session, owner, projectID, input.ID, DramaCastEditCommandRequest{UpdateDramaCastRequest: fields, CommandID: commandID, PreviewID: id})
	case "shot":
		fields := *input.fields.Shot
		id, err := preview("shot.edit", DramaActionTarget{ShotID: input.ID}, DramaSavePreviewInput{Shot: &fields})
		if err != nil {
			return nil, err
		}
		return s.UpdateStudioDramaShotCommand(ctx, session, owner, projectID, input.ID, DramaShotEditCommandRequest{UpdateDramaShotRequest: fields, CommandID: commandID, PreviewID: id})
	case "segment":
		fields := *input.fields.Segment
		id, err := preview("segment.edit", DramaActionTarget{EpisodeID: input.EpisodeID, Segments: []int{*input.Index}}, DramaSavePreviewInput{Segment: &fields})
		if err != nil {
			return nil, err
		}
		return s.UpdateStudioDramaSegmentCommand(ctx, session, owner, projectID, input.EpisodeID, *input.Index, DramaSegmentEditCommandRequest{UpdateDramaSegmentRequest: fields, CommandID: commandID, PreviewID: id})
	case "chapter":
		fields := *input.fields.Chapter
		id, err := preview("chapter.edit", DramaActionTarget{ChapterID: input.ID}, DramaSavePreviewInput{Chapter: &fields})
		if err != nil {
			return nil, err
		}
		return s.UpdateStudioDramaChapterCommand(ctx, session, owner, projectID, input.ID, DramaChapterEditCommandRequest{UpdateDramaChapterRequest: fields, CommandID: commandID, PreviewID: id})
	case "episode":
		fields := input.episode
		return s.UpdateStudioDramaEpisodeCommand(ctx, session, owner, projectID, input.ID, DramaEpisodeEditCommandRequest{UpdateDramaEpisodeRequest: fields, CommandID: commandID})
	}
	return nil, BadAuthRequest("不支持的作品编辑对象")
}
