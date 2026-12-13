package app

import (
	"context"
	"net/url"
	"strings"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/model"
)

type StudioAccountSummary struct {
	UserID               string                              `json:"userId"`
	DisplayName          string                              `json:"displayName"`
	AvatarURL            string                              `json:"avatarUrl,omitempty"`
	WorkspaceID          string                              `json:"workspaceId"`
	WorkspaceName        string                              `json:"workspaceName"`
	WorkspaceKind        string                              `json:"workspaceKind"`
	MembershipGeneration int64                               `json:"membershipGeneration"`
	Membership           platformclient.AccountMembership    `json:"membership"`
	Benefits             platformclient.AccountBenefits      `json:"benefits"`
	Spending             platformclient.AccountSpending      `json:"spending"`
	Capabilities         platformclient.AccountCapabilities  `json:"capabilities"`
	Balance              platformclient.AccountBalance       `json:"balance"`
	Applications         []platformclient.AccountApplication `json:"applications"`
	AccountURL           string                              `json:"accountUrl,omitempty"`
	WalletURL            string                              `json:"walletUrl,omitempty"`
	UsageURL             string                              `json:"usageUrl,omitempty"`
}

func (s *Service) StudioAccountSummary(ctx context.Context, session platformclient.SessionContext, user *model.User, workspaceID, canvasID string, generation *int64) (*StudioAccountSummary, *platformclient.Response, error) {
	if s.studioPlatform == nil {
		return nil, nil, NewAppError(503, "Platform 尚未配置")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	entry, response, err := s.StudioWorkspaceContext(ctx, session, user, workspaceID, canvasID, generation)
	if err != nil {
		return nil, response, err
	}
	result, err := s.studioGateway(ctx).Client.AccountSummaryForWorkspace(ctx, session, entry.workspace)
	result.Response.AppendCookies(response.Header)
	if err != nil {
		return nil, response, platformIdentityError(err)
	}
	summary := result.Data
	if summary.User.Status != 1 {
		return nil, response, NewAppError(503, "暂时无法确认当前空间")
	}
	name := summary.User.DisplayName
	if name == "" {
		name = summary.User.Username
	}
	// Registered application links are browser destinations. Platform's Console
	// may be addressed internally by a different origin.
	applications := make([]platformclient.AccountApplication, 0, len(summary.Applications))
	for _, application := range summary.Applications {
		if strings.EqualFold(application.Product, "console") && application.URL == "/console" {
			application.URL = s.StudioConsoleURL() + "/console"
		} else {
			target, parseErr := url.Parse(application.URL)
			if parseErr != nil || target.Scheme != "https" || target.Hostname() == "" || target.User != nil || target.RawQuery != "" || target.Fragment != "" || target.RawPath != "" {
				continue
			}
		}
		applications = append(applications, application)
	}
	return &StudioAccountSummary{
		UserID: s.studioUserID(summary.User.ID), DisplayName: name, AvatarURL: summary.User.AvatarURL,
		WorkspaceID: summary.Workspace.ID, WorkspaceName: summary.Workspace.Name, Balance: summary.Balance,
		WorkspaceKind: summary.Workspace.Kind, MembershipGeneration: summary.Workspace.MembershipGeneration,
		Membership: summary.Membership, Benefits: summary.Benefits, Spending: summary.Spending, Capabilities: summary.Capabilities,
		Applications: applications, AccountURL: s.studioConsoleLink(summary.AccountPath),
		WalletURL: s.studioConsoleLink(summary.WalletPath), UsageURL: s.studioConsoleLink(summary.UsagePath),
	}, response, nil
}

func (s *Service) studioConsoleLink(path string) string {
	u, err := url.ParseRequestURI(path)
	if err != nil || u.IsAbs() || u.Host != "" || u.Path == "" || path[0] != '/' {
		return ""
	}
	// Only the three published Console destinations are accepted.
	switch u.Path {
	case "/console/account", "/console/wallet", "/console/records":
		return s.StudioConsoleURL() + u.RequestURI()
	}
	return ""
}

func (s *Service) studioPersonalAccount(ctx context.Context, session platformclient.SessionContext) (platformclient.AccountSummary, *platformclient.Response, error) {
	if s.studioPlatform == nil {
		return platformclient.AccountSummary{}, nil, NewAppError(503, "Platform 尚未配置")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	result, err := s.studioGateway(ctx).Client.AccountSummary(ctx, session, "")
	if err != nil {
		return platformclient.AccountSummary{}, result.Response, platformIdentityError(err)
	}
	summary := result.Data
	if summary.User.ID <= 0 || summary.User.Status != 1 || summary.Workspace.Kind != "personal" || summary.Workspace.ID == "" || summary.Workspace.ActorUserID != summary.User.ID || summary.Workspace.MembershipGeneration != 0 {
		return platformclient.AccountSummary{}, result.Response, NewAppError(503, "暂时无法确认当前个人空间")
	}
	return summary, result.Response, nil
}
