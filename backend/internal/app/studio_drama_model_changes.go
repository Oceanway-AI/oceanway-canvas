package app

import (
	"context"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platformintegration"
)

// Model changes keep the same production grant and pool. Already submitted task
// envelopes retain the exact model and body accepted for their original command.
func (s *Service) extendStudioDramaModels(owner, projectID string, choices map[string][]DramaModelChoice) error {
	root, authority, changed, err := s.readStudioDramaModelExpansion(owner, projectID, choices)
	if err != nil || !changed {
		return err
	}
	encoded, err := s.encryptStudioValue(authority)
	if err != nil {
		return err
	}
	return s.repo.RefreshStudioDramaCapabilities(owner, projectID, root.EnvelopeEncrypted, encoded)
}

func (s *Service) readStudioDramaModelExpansion(owner, projectID string, choices map[string][]DramaModelChoice) (*model.StudioExecution, *studioDramaAuthority, bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	root, err := s.repo.StudioExecution(owner, projectID)
	if err != nil {
		return nil, nil, false, err
	}
	authority, err := s.readStudioDramaAuthority(owner, projectID)
	if err != nil {
		return nil, nil, false, err
	}
	ctx, err = s.storedProductContext(ctx, authority.Product)
	if err != nil {
		return nil, nil, false, err
	}
	grant, err := s.decryptSettingSecret(authority.grant)
	if err != nil {
		return nil, nil, false, err
	}
	execution := platformclient.ExecutionContext{Authorization: grant}
	changed := false
	if authority.Models == nil {
		authority.Models = map[string]platformintegration.ModelSelection{}
	}
	if authority.Media == nil {
		authority.Media = map[string]studioDramaMediaModel{}
	}
	for kind, models := range choices {
		for _, choice := range models {
			if choice.Empty() {
				continue
			}
			if choice.ChannelID != StudioPlatformChannelID || choice.LogicalModelID != "" {
				return nil, nil, false, BadAuthRequest("请选择当前平台模型")
			}
			if kind == "text" {
				if _, ok := authority.Models[choice.ModelKey]; ok {
					continue
				}
			} else {
				if _, ok := authority.Media[choice.ModelKey]; ok {
					continue
				}
			}
			rows, _, e := studioReadCatalogSummaries(platformclient.ModelSummaryQuery{Query: choice.ModelKey, ModelType: kind, Limit: 50}, func(q platformclient.ModelSummaryQuery) (platformclient.Result[platformclient.ModelSummaryPage], error) {
				return s.studioGateway(ctx).Client.ExecutionModelSummaries(ctx, execution, q)
			}, func(row platformclient.ModelSummary) bool { return row.ModelName == choice.ModelKey })
			if e != nil {
				return nil, nil, false, studioCatalogError(e)
			}
			if len(rows) != 1 {
				return nil, nil, false, BadAuthRequest("本次作品不可使用所选模型：" + choice.ModelKey)
			}
			query := studioSummaryDetailQuery(rows[0], "")
			detail, e := s.studioGateway(ctx).Client.ExecutionModelDetail(ctx, execution, query)
			if e != nil {
				return nil, nil, false, studioCatalogError(e)
			}
			if e = studioValidateCatalogDetail(detail.Data, query); e != nil {
				return nil, nil, false, e
			}
			if kind == "text" {
				selection, e := platformintegration.SelectModel(detail.Data.Model, "")
				if e != nil {
					return nil, nil, false, e
				}
				if selection.TextCapability == nil || selection.TextCapability.MaxOutputTokens <= 0 {
					return nil, nil, false, BadAuthRequest("平台尚未配置该文字模型的输出上限")
				}
				authority.Models[selection.Name] = selection
			} else {
				media, e := studioDramaMediaFromDetail(detail.Data)
				if e != nil {
					return nil, nil, false, e
				}
				authority.Media[choice.ModelKey] = media
			}
			changed = true
		}
	}
	return root, authority, changed, nil
}
