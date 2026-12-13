package app

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"gorm.io/gorm"
	"net/url"
	"yingce/backend/internal/model"
)

type SuiteSlotView struct {
	Target   SuiteSlotTarget      `json:"target"`
	Baseline SuiteSlotBaseline    `json:"baseline"`
	Label    string               `json:"label"`
	Excerpt  string               `json:"excerpt"`
	SkuIDs   []string             `json:"skuIds,omitempty"`
	Current  *model.SuiteAdoption `json:"current,omitempty"`
}
type SuiteProjectSnapshot struct {
	SuiteProjectContext
	Slots     []SuiteSlotView `json:"slots"`
	Truncated bool            `json:"truncated"`
	SourceURL string          `json:"sourceUrl"`
}

func (s *Service) suiteProjectSlots(ctx context.Context, user string, ref SuiteProjectRef) ([]SuiteSlotView, bool, error) {
	rows, err := s.repo.WithContext(ctx).SuiteSourceSnapshot(user, ref.OwnerProduct, ref.ProjectID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = NotFound("源项目不存在或无权访问")
	}
	if err != nil {
		return nil, false, err
	}
	slots := []SuiteSlotView{}
	addCurrent := func(slot *SuiteSlotView, id string) error {
		if id == "" {
			return nil
		}
		row, err := s.repo.WithContext(ctx).SuiteAdoptionForUser(user, id)
		if err != nil {
			return NewAppError(503, "当前采用记录暂不可读取")
		}
		var target SuiteSlotTarget
		if json.Unmarshal([]byte(row.TargetJSON), &target) != nil || target.Project != ref || target.SlotID != slot.Target.SlotID || target.ShotID != slot.Target.ShotID || target.TargetProductID != slot.Target.TargetProductID {
			return NewAppError(503, "当前采用目标无法确认")
		}
		slot.Current = row
		return nil
	}
	if rows.Commerce != nil {
		p := rows.Commerce
		facts, err := suiteCommerceFactsDigest(p.DraftJSON)
		if err != nil {
			return nil, false, err
		}
		if p.TargetProductID == "" {
			return slots, false, nil
		}
		var draft EcommerceDraft
		if json.Unmarshal([]byte(p.DraftJSON), &draft) != nil {
			return nil, false, NewAppError(409, "商品资料不可读取")
		}
		slot := SuiteSlotView{Target: SuiteSlotTarget{Project: ref, SlotID: "main-image", TargetProductID: p.TargetProductID}, Baseline: SuiteSlotBaseline{SourceRevision: p.Revision, SlotRevision: p.MainImageRevision, FactsDigest: facts}, Label: "商品主图", SkuIDs: []string{}}
		for _, sku := range draft.Skus {
			slot.SkuIDs = append(slot.SkuIDs, sku.ID)
		}
		if err = addCurrent(&slot, p.MainImageAdoptionID); err != nil {
			return nil, false, err
		}
		slots = append(slots, slot)
	} else {
		episodes := map[string]model.DramaEpisode{}
		for _, ep := range rows.Episodes {
			episodes[ep.ID] = ep
		}
		for _, shot := range rows.Shots {
			ep, ok := episodes[shot.EpisodeID]
			if !ok {
				continue
			}
			slot := SuiteSlotView{Target: SuiteSlotTarget{Project: ref, SlotID: "still", EpisodeID: ep.ID, ShotID: shot.ID}, Baseline: SuiteSlotBaseline{SourceRevision: ep.Revision, SlotRevision: shot.StillRevision}, Label: ep.Title + " · " + truncateRunes(shot.Scene, 120), Excerpt: truncateRunes(shot.Action, 1000)}
			if err = addCurrent(&slot, shot.StillAdoptionID); err != nil {
				return nil, false, err
			}
			slots = append(slots, slot)
		}
	}
	return slots, rows.Truncated, nil
}
func (s *Service) suiteSourceURL(ref SuiteProjectRef, target *SuiteSlotTarget) string {
	return suiteProjectURL(s.SiteURLs()[ref.OwnerProduct], ref, target)
}
func suiteProjectURL(base string, ref SuiteProjectRef, target *SuiteSlotTarget) string {
	if ref.OwnerProduct == "commerce" {
		q := url.Values{"project": []string{ref.ProjectID}}
		return base + "/ecommerce?" + q.Encode()
	}
	path := base + "/projects/" + url.PathEscape(ref.ProjectID)
	if target != nil && target.EpisodeID != "" {
		return path + "/e/" + url.PathEscape(target.EpisodeID) + "?" + url.Values{"shot": []string{target.ShotID}, "tab": []string{"board"}}.Encode()
	}
	return path + "?manual=1"
}
func (s *Service) SuiteSourceSnapshot(ctx context.Context, session platformclient.SessionContext, user *model.User, ref SuiteProjectRef) (*SuiteProjectSnapshot, *platformclient.Response, error) {
	project, response, err := s.SuiteSourceContext(ctx, session, user, ref)
	if err != nil {
		return nil, response, err
	}
	slots, truncated, err := s.suiteProjectSlots(ctx, user.ID, ref)
	if err != nil {
		return nil, response, err
	}
	return &SuiteProjectSnapshot{SuiteProjectContext: *project, Slots: slots, Truncated: truncated, SourceURL: s.suiteSourceURL(ref, nil)}, response, nil
}
func (s *Service) SuiteLocalProject(ctx context.Context, session platformclient.SessionContext, user *model.User, project string) (*SuiteProjectSnapshot, *platformclient.Response, error) {
	if user == nil || !user.PlatformAuthenticated {
		return nil, nil, Unauthorized("请登录 OceanWay 账号")
	}
	row, err := s.repo.WithContext(ctx).ProjectForUser(user.ID, project)
	if err != nil {
		return nil, nil, NotFound("项目不存在或无权访问")
	}
	return s.SuiteSourceSnapshot(ctx, session, user, SuiteProjectRef{OwnerProduct: row.HomeSite, WorkspaceID: row.PlatformWorkspaceID, ProjectID: row.ID})
}
func (s *Service) SuiteEnableCommerceProduct(ctx context.Context, session platformclient.SessionContext, user *model.User, project string, revision int64) (*model.EcommerceProject, *platformclient.Response, error) {
	view, response, err := s.SuiteLocalProject(ctx, session, user, project)
	if err != nil {
		return nil, response, err
	}
	if view.Ref.OwnerProduct != "commerce" {
		return nil, response, Forbidden("请在 Commerce 确认目标商品")
	}
	result, err := s.enableSuiteCommerceProduct(ctx, user.ID, project, revision)
	return result, response, err
}
