package app

import "time"

// Only an informational receipt is exposed to the Agent. Never share the
// encrypted preview ID, media request, temporary credentials or budget grant.
type dramaQuoteTarget struct {
	owner, project, episode, segment                     string
	productionRevision, episodeRevision, segmentRevision int64
}

type dramaLastQuote struct {
	SegmentID string `json:"segmentId"`
	Model     string `json:"model"`
	Points    string `json:"points"`
	AsOf      string `json:"asOf"`
	Note      string `json:"note"`
	started   time.Time
}

func (s *Service) rememberDramaQuote(owner, project string, req DramaActionPreviewRequest, p *dramaActionPrepared, started time.Time) {
	if req.Operation != "segment.generate" || len(req.ExpectedSegments) != 1 || req.ExpectedProductionRevision == nil || req.ExpectedEpisodeRevision == nil {
		return
	}
	seg := req.ExpectedSegments[0]
	key := dramaQuoteTarget{owner, project, req.Target.EpisodeID, seg.ID, *req.ExpectedProductionRevision, *req.ExpectedEpisodeRevision, seg.Revision}
	cache := &s.studioDramaCatalog
	cache.Lock()
	defer cache.Unlock()
	if cache.lastPreview[key].started.After(started) {
		return
	}
	if cache.lastPreview == nil || len(cache.lastPreview) >= 64 {
		cache.lastPreview = make(map[dramaQuoteTarget]dramaLastQuote)
	}
	quote := dramaLastQuote{started: started}
	if binding, ok := p.Bindings[seg.ID]; ok && p.View.Allowed {
		quote.SegmentID, quote.Model, quote.Points = seg.ID, binding.Model, binding.QuotedPoints
		quote.AsOf = started.UTC().Format(time.RFC3339)
		quote.Note = "本段最近一次预检报价，可能含临时换模。未更改已保存模型或预算，执行前仍须按当前请求核价。"
	}
	cache.lastPreview[key] = quote
}

func (s *Service) lastDramaQuote(key dramaQuoteTarget, now time.Time) (dramaLastQuote, bool) {
	cache := &s.studioDramaCatalog
	cache.Lock()
	defer cache.Unlock()
	q := cache.lastPreview[key]
	return q, q.Points != "" && !q.started.After(now) && now.Before(q.started.Add(dramaEstimateTTL))
}
