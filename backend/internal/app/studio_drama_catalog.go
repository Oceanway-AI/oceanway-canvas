package app

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/platformintegration"
)

// Use the original workbench's image-aware planning default, from Platform only.
func (s *Service) StudioCommerceModels(ctx context.Context, session platformclient.SessionContext) (EcommerceAgentSetting, *platformclient.Response, error) {
	ctx = s.domainContext(ctx, "commerce")
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	response := &platformclient.Response{Header: make(http.Header)}
	items, _, err := studioReadCatalogSummaries(platformclient.ModelSummaryQuery{ModelType: "text", DefaultsOnly: true, Limit: 50}, func(q platformclient.ModelSummaryQuery) (platformclient.Result[platformclient.ModelSummaryPage], error) {
		row, err := s.studioGateway(ctx).Client.ModelSummaries(ctx, session, q)
		row.Response.AppendCookies(response.Header)
		return row, err
	}, nil)
	if err != nil {
		return EcommerceAgentSetting{}, response, studioCatalogError(err)
	}
	for _, summary := range items {
		if !summary.IsDefault || summary.InvocationStatus != "published_text" {
			continue
		}
		q := studioSummaryDetailQuery(summary, "")
		d, err := s.studioGateway(ctx).Client.ModelDetail(ctx, session, q)
		d.Response.AppendCookies(response.Header)
		if err != nil {
			return EcommerceAgentSetting{}, response, studioCatalogError(err)
		}
		if err = studioValidateCatalogDetail(d.Data, q); err != nil {
			return EcommerceAgentSetting{}, response, err
		}
		m := d.Data.Model
		if _, err = platformintegration.SelectModel(m, ""); err != nil {
			continue
		}
		if policy := d.Data.AgentImagePolicy(); policy == nil {
			continue
		} else if _, err = studioImageReferences(policy, m.TextCapability()); err != nil {
			continue
		}
		return EcommerceAgentSetting{ChannelID: StudioPlatformChannelID, ChannelModelID: strconv.Itoa(m.ID), ModelKey: m.ModelName}, response, nil
	}
	return EcommerceAgentSetting{}, response, nil
}

type studioDramaCatalogEntry struct {
	scope                       studioCatalogScope
	revision                    string
	textRevision, mediaRevision string
	prices                      *dramaEstimatePrices
	freshUntil                  time.Time
	catalog                     DramaModelCatalog
	videos                      map[string]dramaVideoProfile
}

type studioDramaCatalogCache struct {
	sync.Mutex

	entries     [8]studioDramaCatalogEntry
	lastPreview map[dramaQuoteTarget]dramaLastQuote
	next        int
}

// The unfiltered summary revision is scoped by Platform to actor, product,
// payer, visibility, prices and default choices. Never reuse without a live check.
func (s *Service) StudioDramaModels(ctx context.Context, session platformclient.SessionContext, user string) (DramaModelCatalog, map[string]dramaVideoProfile, *platformclient.Response, error) {
	ctx = s.domainContext(ctx, "drama")
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	page, err := s.studioGateway(ctx).Client.ModelSummaries(ctx, session, platformclient.ModelSummaryQuery{Limit: 1})
	if err != nil {
		return DramaModelCatalog{}, nil, page.Response, studioCatalogError(err)
	}
	revision := page.Data.CatalogRevision
	if revision == "" || page.Data.State != "summary" || page.Data.Version != platformclient.ModelCatalogVersion {
		return DramaModelCatalog{}, nil, page.Response, NewAppError(502, "平台模型目录版本无效")
	}
	scope := s.dramaEstimateScope(ctx, session, user)
	cache := &s.studioDramaCatalog
	cache.Lock()
	for i := range cache.entries {
		entry := &cache.entries[i]
		if entry.revision == revision && entry.scope == scope {
			entry.freshUntil = time.Now().Add(dramaEstimateTTL)
			cached := *entry
			cache.Unlock()
			return cached.catalog, cached.videos, page.Response, nil
		}
	}
	cache.Unlock()
	supply, response, err := s.StudioModelCatalog(ctx, session)
	response.AppendCookies(page.Response.Header)
	if err != nil {
		return DramaModelCatalog{}, nil, page.Response, err
	}
	result := DramaModelCatalog{CatalogRevision: revision, Options: map[string][]DramaModelOption{}, Unavailable: map[string][]DramaModelUnavailable{}}
	videos := map[string]dramaVideoProfile{}
	prices := newDramaEstimatePrices()
	for _, kind := range dramaCapabilities {
		result.Options[kind] = []DramaModelOption{}
		result.Unavailable[kind] = []DramaModelUnavailable{}
	}
	for _, channel := range supply.Channels {
		for _, row := range channel.Models {
			if _, ok := result.Options[row.Capability]; !ok {
				continue
			}
			choice := DramaModelChoice{ChannelID: channel.ID, ModelKey: row.ModelKey, Label: row.DisplayName}
			var item platformclient.Model
			if json.Unmarshal(row.Platform, &item) == nil && item.ModelName == row.ModelKey && item.ModelType == row.Capability {
				prices.addModel(item)
			}
			o := DramaModelOption{Choice: choice, Capability: row.Capability, Label: row.DisplayName, PriceLabel: row.PriceLabel}
			reason := row.UnavailableReason
			if !row.Available && reason == "" {
				reason = "当前账号不可用"
			}
			raw, _ := json.Marshal(row.CapabilityConfig)
			var caps ModelCapabilityConfig
			if json.Unmarshal(raw, &caps) != nil {
				reason = "平台模型参数无效"
			} else if reason == "" {
				media := studioDramaMediaModel{Caps: caps, Defaults: row.DefaultOptions}
				if item.ModelName == row.ModelKey && item.ModelType == "video" {
					media.Variants = studioDramaManagedVariants(item)
				}
				var profile dramaVideoProfile
				profile, reason = studioDramaOptionMedia(&o, media)
				if row.Capability == "video" && reason == "" {
					videos[row.ModelKey] = profile
				}
			}
			if reason != "" {
				result.Unavailable[row.Capability] = append(result.Unavailable[row.Capability], DramaModelUnavailable{Choice: choice, Reason: reason})
			} else {
				result.Options[row.Capability] = append(result.Options[row.Capability], o)
				if row.platformDefault {
					setDramaModelChoice(&result.Defaults, row.Capability, choice)
				}
			}
		}
	}
	cache.Lock()
	for i := range cache.entries {
		if cache.entries[i].scope == scope {
			cache.entries[i] = studioDramaCatalogEntry{}
		}
	}
	cache.entries[cache.next] = studioDramaCatalogEntry{scope: scope, revision: revision, catalog: result, videos: videos, prices: prices, freshUntil: time.Now().Add(dramaEstimateTTL)}
	cache.next = (cache.next + 1) % len(cache.entries)
	cache.Unlock()
	return result, videos, page.Response, nil
}

func (s *Service) StudioDramaEstimate(ctx context.Context, session platformclient.SessionContext, user string, req DramaEstimateRequest) (DramaEstimate, *platformclient.Response, error) {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	req.Settings.EpisodeMode = firstNonEmpty(req.Settings.EpisodeMode, req.EpisodeMode)
	settings := req.Settings.normalized()
	samples := []dramaSample{{kind: "video", choice: settings.Models.Video}}
	for _, step := range []string{DramaStepBible, DramaStepScript, DramaStepPrompt, DramaStepPlan} {
		if step != DramaStepPlan || settings.EpisodeMode != DramaEpisodeModeChapter {
			samples = append(samples, dramaSample{kind: "text", choice: settings.Models.textFor(step)})
		}
	}
	for _, kind := range []string{"character", "prop", "scene"} {
		samples = append(samples, dramaSample{kind: kind, choice: settings.Models.imageFor(kind)})
	}
	entry, response, err := s.dramaEstimateCatalog(ctx, session, user, samples)
	if err != nil {
		return DramaEstimate{}, response, err
	}
	profile, ok := entry.videos[settings.Models.Video.ModelKey]
	if !ok || settings.Models.Video.ChannelID != StudioPlatformChannelID {
		return DramaEstimate{}, response, BadAuthRequest("请选择当前平台目录内的视频模型")
	}
	estimate, err := estimateDramaWork(req, settings, settings.Models, profile)
	if err != nil {
		return estimate, response, err
	}
	return s.studioPriceDramaEstimate(ctx, session, user, req, settings, profile, estimate, response, entry.prices)
}
