package app

import (
	"context"
	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/model"
)

type SuiteAgentSource struct {
	ActorID   string           `json:"actorId"`
	CanvasID  string           `json:"canvasId"`
	Project   SuiteProjectRef  `json:"project"`
	Revision  int64            `json:"revision"`
	Title     string           `json:"title"`
	Slots     []SuiteAgentSlot `json:"slots"`
	Truncated bool             `json:"truncated"`
	Authority string           `json:"authority"`
}
type SuiteAgentSlot struct {
	Target   SuiteSlotTarget   `json:"target"`
	Baseline SuiteSlotBaseline `json:"baseline"`
	Label    string            `json:"label"`
	Excerpt  string            `json:"excerpt"`
}

func suiteAgentSource(actor, canvas string, snapshot *SuiteProjectSnapshot) *SuiteAgentSource {
	if snapshot == nil {
		return nil
	}
	out := &SuiteAgentSource{ActorID: actor, CanvasID: canvas, Project: snapshot.Ref, Revision: snapshot.Revision, Title: snapshot.Title, Truncated: snapshot.Truncated || len(snapshot.Slots) > 12, Authority: "只读项目观察；画布操作仍受当前画布授权约束；业务采用须明确确认", Slots: []SuiteAgentSlot{}}
	for _, slot := range snapshot.Slots[:min(12, len(snapshot.Slots))] {
		out.Slots = append(out.Slots, SuiteAgentSlot{Target: slot.Target, Baseline: slot.Baseline, Label: slot.Label, Excerpt: truncateRunes(slot.Excerpt, 1000)})
	}
	return out
}
func (s *Service) suiteAgentAdmission(ctx context.Context, session platformclient.SessionContext, userID string, req *CloudAgentRequest) (*platformclient.Response, error) {
	req.SuiteSource = nil
	req.suiteSource = nil
	if req.CanvasID == "" {
		return nil, nil
	}
	view, response, err := s.SuiteCanvasContext(ctx, session, &model.User{ID: userID, PlatformAuthenticated: true}, req.CanvasID)
	if err != nil {
		return response, err
	}
	req.suiteSource = suiteAgentSource(userID, req.CanvasID, view.Snapshot)
	return response, nil
}
