package app

import (
	"context"
	"encoding/json"
	"math/big"
	"net/http"
	"sync"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"golang.org/x/sync/errgroup"
	"golang.org/x/sync/singleflight"
)

// Only planning samples use this short-lived catalog. Admission, actual
// action previews and the run balance never read these prices.
const dramaEstimateTTL = 30 * time.Second

type dramaEstimatePrices struct {
	models   map[string]platformclient.ModelDetail
	hints    map[string]platformclient.ModelDetailQuery
	mu       sync.Mutex
	units    map[string]dramaUnitPrice
	projects map[string]dramaPlanningQuote
	loading  singleflight.Group
}
type dramaUnitPrice struct {
	amount  *big.Rat
	expires time.Time
}

func newDramaEstimatePrices() *dramaEstimatePrices {
	return &dramaEstimatePrices{hints: map[string]platformclient.ModelDetailQuery{}, models: map[string]platformclient.ModelDetail{}, units: map[string]dramaUnitPrice{}}
}
func (p *dramaEstimatePrices) addModel(m platformclient.Model) {
	d := platformclient.ModelDetail{Model: m}
	if m.ModelType != "text" {
		var profile struct {
			Revision   string `json:"revision"`
			Connection int64  `json:"connection_revision"`
		}
		if json.Unmarshal(m.MediaGenerationProfile, &profile) != nil || profile.Revision == "" || profile.Connection < 1 {
			return
		}
		d.CapabilityRevision, d.ConnectionRevision = profile.Revision, profile.Connection
	}
	p.models[m.ModelType+":"+m.ModelName] = d
}

// Older supply records omit media revisions. Resolve the detail once per
// catalog version, including when multiple views ask for it at the same time.
func (p *dramaEstimatePrices) model(key string, read func() (platformclient.ModelDetail, error)) (platformclient.ModelDetail, error) {
	value, err, _ := p.loading.Do("detail:"+key, func() (any, error) {
		p.mu.Lock()
		d, found := p.models[key]
		p.mu.Unlock()
		if found {
			return d, nil
		}
		d, err := read()
		if err != nil {
			return nil, err
		}
		p.mu.Lock()
		p.models[key] = d
		p.mu.Unlock()
		return d, nil
	})
	if err != nil {
		return platformclient.ModelDetail{}, err
	}
	return value.(platformclient.ModelDetail), nil
}

func (s *Service) dramaEstimateScope(ctx context.Context, session platformclient.SessionContext, user string) studioCatalogScope {
	// The session is authenticated before the handler. Digest the cookie for
	// isolation between sessions; never keep it or any response header.
	return s.studioCatalogScope(ctx, user, session, session.Cookie)
}

// Observing a changed picker revision invalidates earlier estimates. Browsing
// a catalog or polling the project must not extend the estimate lifetime.
func (cache *studioDramaCatalogCache) planningPrices(scope studioCatalogScope, text, media string) *dramaEstimatePrices {
	cache.Lock()
	defer cache.Unlock()
	var entry *studioDramaCatalogEntry
	for i := range cache.entries {
		if cache.entries[i].scope == scope {
			entry = &cache.entries[i]
			break
		}
	}
	if entry == nil {
		entry = &cache.entries[cache.next]
		cache.next = (cache.next + 1) % len(cache.entries)
		*entry = studioDramaCatalogEntry{scope: scope}
	}
	if entry.prices == nil || !time.Now().Before(entry.freshUntil) ||
		(text != "" && entry.textRevision != "" && text != entry.textRevision) ||
		(media != "" && entry.mediaRevision != "" && media != entry.mediaRevision) ||
		(entry.revision != "" && (text != "" || media != "")) {
		// Domains finish independently. A media change must not forget which
		// text revision to invalidate on the next refresh (and vice versa).
		*entry = studioDramaCatalogEntry{
			scope: scope, textRevision: entry.textRevision, mediaRevision: entry.mediaRevision,
			prices: newDramaEstimatePrices(), freshUntil: time.Now().Add(dramaEstimateTTL),
		}
	}
	if text != "" {
		entry.textRevision = text
	}
	if media != "" {
		entry.mediaRevision = media
	}
	return entry.prices
}

// Reuse only server-verified version constraints from the personal picker.
// The versioned detail endpoint rechecks the actual model and price.
func (s *Service) rememberDramaPickerVersions(ctx context.Context, session platformclient.SessionContext, user string, d platformclient.MediaPickerDelta) {
	scope := s.dramaEstimateScope(ctx, session, user)
	if scope.user == "" || d.Revision == "" {
		return
	}
	prices := s.studioDramaCatalog.planningPrices(scope, "", d.Revision)
	prices.mu.Lock()
	defer prices.mu.Unlock()
	for _, row := range d.Upsert {
		var price struct {
			Version string `json:"version"`
		}
		if row.Submission != "workbench" || json.Unmarshal(row.Price, &price) != nil || price.Version == "" || row.CapabilityRevision == "" || row.ConnectionRevision <= 0 {
			continue
		}
		prices.hints[row.ModelType+":"+row.ModelName] = platformclient.ModelDetailQuery{ModelName: row.ModelName, ExpectedPriceVersion: price.Version, ExpectedCapabilityRevision: row.CapabilityRevision, ExpectedConnectionRevision: row.ConnectionRevision}
	}
}

func (s *Service) rememberDramaTextVersions(ctx context.Context, session platformclient.SessionContext, user string, page platformclient.ModelSummaryPage) {
	scope := s.dramaEstimateScope(ctx, session, user)
	if scope.user == "" || page.CatalogRevision == "" {
		return
	}
	prices := s.studioDramaCatalog.planningPrices(scope, page.CatalogRevision, "")
	prices.mu.Lock()
	defer prices.mu.Unlock()
	for _, row := range page.Items {
		if row.ModelType == "text" && row.InvocationStatus == "published_text" && row.PriceVersion != "" {
			// Compact summaries omit rates. In that case only the pinned
			// detail can supply the price.
			if price, ok := studioDramaReadPublicPrice(row.Price); ok && price.Version == row.PriceVersion && row.TextCapabilityComplete && (len(price.Rates) > 0 || len(price.Tiers) > 0) {
				prices.addModel(row.Model)
			} else {
				prices.hints["text:"+row.ModelName] = studioSummaryDetailQuery(row, "")
			}
		}
	}
}

// A direct project link can arrive before either picker domain. Load only the
// distinct saved selections without waiting for an unrelated catalog page.
func (s *Service) dramaEstimateCatalog(ctx context.Context, session platformclient.SessionContext, user string, samples []dramaSample) (studioDramaCatalogEntry, *platformclient.Response, error) {
	ctx = s.domainContext(ctx, "drama")
	scope := s.dramaEstimateScope(ctx, session, user)
	if scope.user == "" {
		return studioDramaCatalogEntry{}, nil, Unauthorized("请登录 OceanWay 账号")
	}
	response := &platformclient.Response{Header: make(http.Header)}
	unique := make(map[string]dramaSample)
	for _, sample := range samples {
		if sample.choice.ChannelID != StudioPlatformChannelID || sample.choice.LogicalModelID != "" || sample.choice.ModelKey == "" {
			return studioDramaCatalogEntry{}, response, BadAuthRequest("请选择当前平台目录内的模型")
		}
		unique[sample.key()] = sample
	}
	prices := s.studioDramaCatalog.planningPrices(scope, "", "")
	entry := studioDramaCatalogEntry{prices: prices, videos: map[string]dramaVideoProfile{}}
	var mu sync.Mutex
	group, work := errgroup.WithContext(ctx)
	group.SetLimit(4)
	for key, sample := range unique {
		group.Go(func() error {
			part := &platformclient.Response{Header: make(http.Header)}
			defer func() {
				mu.Lock()
				part.AppendCookies(response.Header)
				mu.Unlock()
			}()
			d, err := prices.model(key, func() (platformclient.ModelDetail, error) {
				prices.mu.Lock()
				query, ok := prices.hints[key]
				prices.mu.Unlock()
				if ok {
					return s.dramaVersionedDetail(work, session, query, part)
				}
				return s.dramaSampleDetail(work, session, sample.choice, sample.modelType(), part)
			})
			if err != nil {
				return err
			}
			if d.Model.ModelName != sample.choice.ModelKey || d.Model.ModelType != sample.modelType() {
				return NewAppError(http.StatusConflict, "模型目录已更新，请重新估价")
			}
			if sample.kind != "video" {
				return nil
			}
			media, err := studioDramaPlanningMedia(d)
			if err != nil {
				return err
			}
			profile, err := studioDramaVideoProfile(media, d.Model.ModelName)
			if err != nil {
				return BadAuthRequest(err.Error())
			}
			mu.Lock()
			entry.videos[d.Model.ModelName] = profile
			mu.Unlock()
			return nil
		})
	}
	err := group.Wait()
	return entry, response, err
}
func (p *dramaEstimatePrices) unit(ctx context.Context, key string, read func() (*big.Rat, error)) (*big.Rat, error) {
	value, err, _ := p.loading.Do(key, func() (any, error) {
		p.mu.Lock()
		unit, ok := p.units[key]
		p.mu.Unlock()
		if ok && time.Now().Before(unit.expires) {
			return unit.amount, nil
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		amount, err := read()
		if err == nil && amount != nil {
			p.mu.Lock()
			if len(p.units) >= 128 {
				clear(p.units)
			}
			p.units[key] = dramaUnitPrice{amount, time.Now().Add(dramaEstimateTTL)}
			p.mu.Unlock()
		}
		return amount, err
	})
	if err != nil {
		return nil, err
	}
	amount, _ := value.(*big.Rat)
	if amount == nil {
		return nil, nil
	}
	return new(big.Rat).Set(amount), nil
}
