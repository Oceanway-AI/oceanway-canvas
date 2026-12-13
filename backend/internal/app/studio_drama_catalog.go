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
	user, host, revision string
	catalog              DramaModelCatalog
	videos               map[string]dramaVideoProfile
}

type studioDramaCatalogCache struct {
	sync.Mutex
	entries [8]studioDramaCatalogEntry
	next    int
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
	cache := &s.studioDramaCatalog
	cache.Lock()
	for _, entry := range cache.entries {
		if entry.revision == revision && entry.user == user && entry.host == session.Host {
			cache.Unlock()
			return entry.catalog, entry.videos, page.Response, nil
		}
	}
	cache.Unlock()
	supply, response, err := s.StudioModelCatalog(ctx, session)
	response.AppendCookies(page.Response.Header)
	if err != nil {
		return DramaModelCatalog{}, nil, page.Response, err
	}
	result := DramaModelCatalog{Options: map[string][]DramaModelOption{}, Unavailable: map[string][]DramaModelUnavailable{}}
	videos := map[string]dramaVideoProfile{}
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
			o := DramaModelOption{Choice: choice, Capability: row.Capability, Label: row.DisplayName, PriceLabel: row.PriceLabel}
			reason := row.UnavailableReason
			if !row.Available && reason == "" {
				reason = "当前账号不可用"
			}
			raw, _ := json.Marshal(row.CapabilityConfig)
			var caps ModelCapabilityConfig
			if json.Unmarshal(raw, &caps) != nil {
				reason = "平台模型参数无效"
			} else if row.Capability == "video" {
				media := studioDramaMediaModel{Caps: caps}
				var item platformclient.Model
				if json.Unmarshal(row.Platform, &item) == nil && item.ModelName == row.ModelKey && item.ModelType == "video" {
					media.Variants = studioDramaManagedVariants(item)
				}
				p, err := studioDramaVideoProfile(media, row.ModelKey)
				if err != nil {
					reason = err.Error()
				} else {
					o.VideoDuration = &p.video.Duration
					o.VideoRatios, o.MaxVideoSeconds, o.TailFrameChain = p.ratios(), p.maxSeconds(), p.supportsTailFrame()
					o.VideoResolutions, o.DefaultVideoResolution = dramaVideoResolutionsFor(p.video)
					o.GenerateAudio, o.MinReferenceImages, o.MaxAudios = &p.GenerateAudio, p.MinImages, p.MaxAudios
					if reason == "" {
						videos[row.ModelKey] = p
					}
				}
			} else if row.Capability == "image" && caps.Image != nil {
				if spec, err := CapabilitySpecFromModelCapabilityConfig(&caps, "image"); err == nil {
					o.ImageResolutions, o.DefaultImageResolution = dramaImageTiersFor(spec), dramaDefaultImageTier(spec, row.DefaultOptions)
					for _, ratio := range dramaAssetRatios {
						if dramaImageRequestForSpec(spec, row.DefaultOptions, ratio, "").Issue == "" {
							o.ImageRatios = append(o.ImageRatios, ratio)
						}
					}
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
	cache.entries[cache.next] = studioDramaCatalogEntry{user: user, host: session.Host, revision: revision, catalog: result, videos: videos}
	cache.next = (cache.next + 1) % len(cache.entries)
	cache.Unlock()
	return result, videos, page.Response, nil
}

func (s *Service) StudioDramaEstimate(ctx context.Context, session platformclient.SessionContext, user string, req DramaEstimateRequest) (DramaEstimate, *platformclient.Response, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	_, videos, response, err := s.StudioDramaModels(ctx, session, user)
	if err != nil {
		return DramaEstimate{}, response, err
	}
	req.Settings.EpisodeMode = firstNonEmpty(req.Settings.EpisodeMode, req.EpisodeMode)
	settings := req.Settings.normalized()
	profile, ok := videos[settings.Models.Video.ModelKey]
	if !ok || settings.Models.Video.ChannelID != StudioPlatformChannelID {
		return DramaEstimate{}, response, BadAuthRequest("请选择当前平台目录内的视频模型")
	}
	estimate, err := estimateDramaWork(req, settings, settings.Models, profile)
	if err != nil {
		return estimate, response, err
	}
	return s.studioPriceDramaEstimate(ctx, session, user, req, settings, profile, estimate, response)
}
