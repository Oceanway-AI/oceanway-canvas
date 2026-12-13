package app

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"net/http"
	"slices"
	"strings"
	"time"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

const suiteLocalScope = "workspace"

type SuiteCandidatePayload struct {
	Environment string            `json:"environment"`
	ID          string            `json:"id"`
	Version     int64             `json:"version"`
	ActorID     string            `json:"actorId"`
	CanvasID    string            `json:"canvasId"`
	CommandID   string            `json:"commandId"`
	Target      SuiteSlotTarget   `json:"target"`
	Baseline    SuiteSlotBaseline `json:"baseline"`
	Media       SuiteFixedMedia   `json:"media"`
}
type SuiteSaveCandidateRequest struct {
	CommandID       string            `json:"commandId"`
	CanvasID        string            `json:"canvasId"`
	CandidateID     string            `json:"candidateId,omitempty"`
	ExpectedVersion int64             `json:"expectedVersion"`
	Target          SuiteSlotTarget   `json:"target"`
	Baseline        SuiteSlotBaseline `json:"baseline"`
	Media           SuiteFixedMedia   `json:"media"`
}
type SuiteCandidateView struct {
	Payload    SuiteCandidatePayload `json:"payload"`
	ResourceID string                `json:"resourceId"`
	CreatedAt  time.Time             `json:"createdAt"`
}
type SuiteCandidatePage struct {
	Items            []SuiteCandidateView  `json:"items"`
	History          []model.SuiteAdoption `json:"history"`
	Truncated        bool                  `json:"truncated"`
	HistoryTruncated bool                  `json:"historyTruncated"`
}
type SuiteAdoptCandidateRequest struct {
	CommandID        string `json:"commandId"`
	CandidateID      string `json:"candidateId"`
	CandidateVersion int64  `json:"candidateVersion"`
}

func suiteID(value string, max int) bool {
	return len(value) <= max && studioMaterialID.MatchString(value)
}
func validSuiteCandidate(p SuiteCandidatePayload) bool {
	t := p.Target
	b := p.Baseline
	m := p.Media
	if !suiteID(p.Environment, 80) || !suiteID(p.ID, 80) || p.Version < 1 || p.Version > 1000000 || !suiteID(p.ActorID, 36) || !suiteID(p.CanvasID, 80) || !suiteID(p.CommandID, 128) || (t.Project.WorkspaceID != "" && !suiteID(t.Project.WorkspaceID, 80)) || !suiteID(t.Project.ProjectID, 36) || b.SourceRevision < 1 || b.SlotRevision < 0 || !suiteID(m.AssetID, 128) || !suiteID(m.VersionID, 128) || !suiteID(m.FileID, 128) || !studioSHA256.MatchString(m.SHA256) {
		return false
	}
	if t.Project.OwnerProduct == "drama" {
		return t.SlotID == "still" && suiteID(t.EpisodeID, 36) && suiteID(t.ShotID, 36) && t.TargetProductID == "" && t.TargetSkuID == "" && b.FactsDigest == ""
	}
	return t.Project.OwnerProduct == "commerce" && t.SlotID == "main-image" && suiteID(t.TargetProductID, 36) && (t.TargetSkuID == "" || suiteID(t.TargetSkuID, 80)) && t.EpisodeID == "" && t.ShotID == "" && studioSHA256.MatchString(b.FactsDigest)
}
func candidatePayload(row *model.SuiteCandidate) (SuiteCandidatePayload, error) {
	var p SuiteCandidatePayload
	if json.Unmarshal([]byte(row.PayloadJSON), &p) != nil || !validSuiteCandidate(p) || suiteDigest([]byte(row.PayloadJSON)) != row.PayloadDigest || p.ID != row.ID || p.Version != row.Version || p.ActorID != row.UserID || p.Environment != row.Environment || p.CanvasID != row.CanvasID || p.Target.Project != (SuiteProjectRef{OwnerProduct: row.OwnerProduct, WorkspaceID: row.WorkspaceID, ProjectID: row.ProjectID}) {
		return p, NewAppError(503, "候选记录无法确认")
	}
	return p, nil
}
func suiteCandidateRow(p SuiteCandidatePayload, resource string, received bool) model.SuiteCandidate {
	raw, _ := json.Marshal(p)
	return model.SuiteCandidate{Environment: p.Environment, ID: p.ID, Version: p.Version, UserID: p.ActorID, WorkspaceID: p.Target.Project.WorkspaceID, OwnerProduct: p.Target.Project.OwnerProduct, ProjectID: p.Target.Project.ProjectID, CanvasID: p.CanvasID, CommandID: p.CommandID, PayloadDigest: suiteDigest(raw), PayloadJSON: string(raw), ResourceID: resource, Received: received, CreatedAt: time.Now()}
}
func suiteCandidateError(err error) error {
	if errors.Is(err, repository.ErrSuiteIntentConflict) {
		return NewAppError(409, "原命令或事件不能更换目标、版本或媒体")
	}
	if errors.Is(err, repository.ErrSuiteSlotConflict) {
		return NewAppError(409, "候选已有新版本，请重新比较")
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return NotFound("候选或源对象不存在或无权访问")
	}
	return err
}
func (s *Service) suiteAdoptImage(ctx context.Context, session platformclient.SessionContext, user string, media SuiteFixedMedia) (*model.Resource, *platformclient.Response, error) {
	c := s.materialCall(ctx, user, session)
	result, err := c.m.Asset(ctx, media.AssetID, media.VersionID)
	c.collect(result.Response)
	if err != nil {
		return nil, c.response, studioMaterialError(err)
	}
	a := result.Data
	if a.AssetID != media.AssetID || a.Version.VersionID != media.VersionID || a.File.FileID != media.FileID || a.File.SHA256 != media.SHA256 || a.Kind != "image" || !strings.HasPrefix(a.File.ContentType, "image/") {
		return nil, c.response, NewAppError(409, "固定图片身份或类型已不匹配")
	}
	resource, err := c.adopt(a, StudioResourceMeta{})
	return resource, c.response, err
}
func suiteCandidateMediaCheck(row model.SuiteCandidate, p SuiteCandidatePayload) func(*repository.Repository) error {
	return func(tx *repository.Repository) error {
		resource, ref, err := tx.SuiteMaterialForUpdate(row.UserID, row.ResourceID)
		if err != nil {
			return err
		}
		if resource.Provider != "platform" || resource.Status != model.ResourceStatusReady || resource.Kind != "image" || ref.BindingID == "" || ref.OwnerID != row.UserID || ref.AssetID != p.Media.AssetID || ref.VersionID != p.Media.VersionID || ref.FileID != p.Media.FileID || ref.SHA256 != p.Media.SHA256 {
			return NewAppError(409, "候选固定图片尚未就绪")
		}
		return nil
	}
}
func collectSuiteResponse(response **platformclient.Response, next *platformclient.Response) {
	if next == nil {
		return
	}
	if *response == nil {
		*response = &platformclient.Response{Header: http.Header{}}
	}
	if (*response).Header == nil {
		(*response).Header = http.Header{}
	}
	next.AppendCookies((*response).Header)
}
func (s *Service) SuiteSaveCandidate(ctx context.Context, session platformclient.SessionContext, user *model.User, in SuiteSaveCandidateRequest) (*SuiteCandidateView, *platformclient.Response, error) {
	view, response, err := s.SuiteCanvasContext(ctx, session, user, in.CanvasID)
	if err != nil {
		return nil, response, err
	}
	if !view.Bound || view.Snapshot == nil || !slices.Contains(view.Snapshot.Actions, "candidate:save") {
		return nil, response, Forbidden("此画布没有可用的来源项目")
	}
	id := in.CandidateID
	if id == "" {
		if in.ExpectedVersion != 0 {
			return nil, response, BadAuthRequest("新候选版本无效")
		}
		id = uuid.NewSHA1(uuid.NameSpaceURL, []byte("suite-candidate\n"+suiteLocalScope+"\n"+user.ID+"\n"+in.CommandID)).String()
	}
	p := SuiteCandidatePayload{Environment: suiteLocalScope, ID: id, Version: in.ExpectedVersion + 1, ActorID: user.ID, CanvasID: in.CanvasID, CommandID: in.CommandID, Target: in.Target, Baseline: in.Baseline, Media: in.Media}
	if !validSuiteCandidate(p) {
		return nil, response, BadAuthRequest("候选目标、版本或固定图片无效")
	}
	intended := suiteCandidateRow(p, "", false)
	prior, lookup := s.repo.WithContext(ctx).SuiteCandidateCommand(p.Environment, user.ID, p.CommandID)
	if lookup == nil {
		if prior.PayloadDigest != intended.PayloadDigest {
			return nil, response, NewAppError(409, "原保存命令不能更换候选内容")
		}
		return &SuiteCandidateView{Payload: p, ResourceID: prior.ResourceID, CreatedAt: prior.CreatedAt}, response, nil
	}
	if !errors.Is(lookup, gorm.ErrRecordNotFound) {
		return nil, response, lookup
	}
	slot, err := suiteSelectedSlot(view.Snapshot, &in.Target)
	if err != nil {
		return nil, response, err
	}
	if slot.Baseline != in.Baseline {
		return nil, response, NewAppError(409, "来源版本已变化，请刷新来源并重新比较")
	}
	ctx, err = s.siteContext(ctx, view.Snapshot.Ref.OwnerProduct)
	if err != nil {
		return nil, response, err
	}
	resource, next, err := s.suiteAdoptImage(ctx, session, user.ID, p.Media)
	collectSuiteResponse(&response, next)
	if err != nil {
		return nil, response, err
	}
	row := suiteCandidateRow(p, resource.ID, false)
	saved, err := s.repo.WithContext(ctx).SaveSuiteCandidate(row, in.ExpectedVersion, suiteCandidateMediaCheck(row, p))
	if err != nil {
		return nil, response, suiteCandidateError(err)
	}
	return &SuiteCandidateView{Payload: p, ResourceID: saved.ResourceID, CreatedAt: saved.CreatedAt}, response, nil
}
func (s *Service) suiteCandidatePage(ctx context.Context, user string, ref SuiteProjectRef) (*SuiteCandidatePage, error) {
	rows, err := s.repo.WithContext(ctx).SuiteCandidateList(suiteLocalScope, user, ref.OwnerProduct, ref.WorkspaceID, ref.ProjectID)
	if err != nil {
		return nil, err
	}
	out := &SuiteCandidatePage{Items: []SuiteCandidateView{}, History: []model.SuiteAdoption{}, Truncated: len(rows) > 100}
	if out.Truncated {
		rows = rows[:100]
	}
	for _, row := range rows {
		p, err := candidatePayload(&row)
		if err != nil {
			return nil, err
		}
		v := SuiteCandidateView{Payload: p, ResourceID: row.ResourceID, CreatedAt: row.CreatedAt}
		out.Items = append(out.Items, v)
	}
	{
		out.History, err = s.repo.WithContext(ctx).SuiteProjectAdoptions(suiteLocalScope, user, ref.ProjectID)
		out.HistoryTruncated = len(out.History) > 100
		if out.HistoryTruncated {
			out.History = out.History[:100]
		}
	}
	return out, err
}
func (s *Service) SuiteCanvasCandidates(ctx context.Context, session platformclient.SessionContext, user *model.User, canvas string) (*SuiteCandidatePage, *platformclient.Response, error) {
	view, response, err := s.SuiteCanvasContext(ctx, session, user, canvas)
	if err != nil {
		return nil, response, err
	}
	if !view.Bound {
		return nil, response, NotFound("画布未关联源项目")
	}
	out, err := s.suiteCandidatePage(ctx, user.ID, view.Snapshot.Ref)
	return out, response, err
}
func (s *Service) SuiteSourceCandidates(ctx context.Context, session platformclient.SessionContext, user *model.User, project string) (*SuiteCandidatePage, *platformclient.Response, error) {
	view, response, err := s.SuiteLocalProject(ctx, session, user, project)
	if err != nil {
		return nil, response, err
	}
	out, err := s.suiteCandidatePage(ctx, user.ID, view.Ref)
	return out, response, err
}
func (s *Service) SuiteAdoptCandidate(ctx context.Context, session platformclient.SessionContext, user *model.User, project string, in SuiteAdoptCandidateRequest) (*model.SuiteAdoption, *platformclient.Response, error) {
	view, response, err := s.SuiteLocalProject(ctx, session, user, project)
	if err != nil {
		return nil, response, err
	}
	if !suiteID(in.CommandID, 128) || !suiteID(in.CandidateID, 80) || in.CandidateVersion < 1 {
		return nil, response, BadAuthRequest("采用命令无效")
	}
	row, err := s.repo.WithContext(ctx).SuiteCandidate(suiteLocalScope, user.ID, in.CandidateID, in.CandidateVersion)
	if err != nil {
		return nil, response, suiteCandidateError(err)
	}
	p, err := candidatePayload(row)
	if err != nil {
		return nil, response, err
	}
	if p.Target.Project != view.Ref || !slices.Contains(view.Actions, "slot:adopt") {
		return nil, response, Forbidden("候选不属于此项目或不可采用")
	}
	commit := suiteSlotCommit{Environment: p.Environment, UserID: user.ID, CommandID: in.CommandID, CandidateID: p.ID, CandidateVersion: p.Version, Target: p.Target, Baseline: p.Baseline, Media: p.Media, ResourceID: row.ResourceID}
	// The project is reauthorized above. A known successful command remains
	// readable after target deletion; it never asks the media service to rebind.
	prior, lookup := s.repo.WithContext(ctx).SuiteAdoptionCommand(p.Environment, user.ID, project, in.CommandID)
	if lookup == nil {
		if prior.PayloadDigest != suiteSlotIntentDigest(commit) {
			return nil, response, NewAppError(409, "原采用命令不能更换候选")
		}
		return prior, response, nil
	}
	if !errors.Is(lookup, gorm.ErrRecordNotFound) {
		return nil, response, lookup
	}
	slot, err := suiteSelectedSlot(view, &p.Target)
	if err != nil {
		return nil, response, err
	}
	if slot.Baseline != p.Baseline {
		return nil, response, NewAppError(409, "源内容或当前采用已变化，请回主画布重新比较并保存新候选版本")
	}
	ctx, err = s.siteContext(ctx, view.Ref.OwnerProduct)
	if err != nil {
		return nil, response, err
	}
	resource, next, err := s.suiteAdoptImage(ctx, session, user.ID, p.Media)
	collectSuiteResponse(&response, next)
	if err != nil {
		return nil, response, err
	}
	commit.ResourceID = resource.ID
	saved, _, err := s.commitSuiteSlot(ctx, commit)
	return saved, response, err
}
