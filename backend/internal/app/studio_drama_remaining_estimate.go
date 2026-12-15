package app

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// The summary is local and non-blocking. The price is resolved separately so a
// slow or unavailable model directory cannot block the project or its canvas.
type DramaRemainingEstimate struct {
	Version           string              `json:"version"`
	Images            int                 `json:"images"`
	Prompts           int                 `json:"prompts"`
	Videos            int                 `json:"videos"`
	Seconds           int                 `json:"seconds"`
	UnplannedEpisodes int                 `json:"unplannedEpisodes"`
	Unresolved        int                 `json:"unresolved"`
	InProgress        int                 `json:"inProgress"`
	Breakdown         *DramaCostBreakdown `json:"breakdown,omitempty"`
	Note              string              `json:"note,omitempty"`
	AsOf              string              `json:"asOf,omitempty"`
	segments          int64
	work              []dramaRemainingItem
}

type dramaRemainingItem struct {
	Kind       string
	Model      DramaModelChoice
	DurationMs int64
}

func dramaRemainingWork(p DramaProductionView, states map[string]*repository.DramaVideoWaitState, readiness map[string]DramaEpisodeAssetReadiness, jobs []model.DramaJob) *DramaRemainingEstimate {
	out := &DramaRemainingEstimate{}
	// A queued job may already have a corresponding media flag. Count it once,
	// and never count a shared cast/look once per episode.
	busy := make(map[string]bool)
	for _, j := range jobs {
		if j.Status != model.DramaJobQueued && j.Status != model.DramaJobRunning {
			continue
		}
		var key string
		switch j.Kind {
		case model.DramaJobCastImage:
			key = j.Kind + ":" + j.CastID
		case model.DramaJobSegmentPrompt, model.DramaJobSegmentVideo:
			key = j.Kind + ":" + j.ShotID
		default:
			continue
		}
		busy[key] = busy[key] || dramaQueueState(j, "") != dramaQueueHeld
	}
	inProgress := func(kind, id, status string) bool {
		// 历史任务未放行时，槽位上保留的 queued 也不代表此次已受理。
		if active, known := busy[kind+":"+id]; known {
			return active
		}
		return mediaBusyStatus(status)
	}
	seen := make(map[string]bool)
	for _, id := range slices.Sorted(maps.Keys(states)) {
		state := states[id]
		for _, asset := range readiness[id].Missing {
			if asset.CastID == "" {
				out.Unresolved++
				continue
			}
			if seen[asset.CastID] {
				continue
			}
			seen[asset.CastID] = true
			if inProgress(model.DramaJobCastImage, asset.CastID, asset.Status) {
				out.InProgress++
				continue
			}
			if asset.Status == "locked" || asset.Status == "description_missing" || asset.Status == "resource_unavailable" || (asset.Kind != "character" && asset.Kind != "prop" && asset.Kind != "scene") {
				out.Unresolved++
				continue
			}
			out.Images++
			out.work = append(out.work, dramaRemainingItem{asset.Kind, p.Settings.Models.imageFor(asset.Kind), 0})
		}
		if state == nil || len(state.Segments) == 0 {
			out.UnplannedEpisodes++
			continue
		}
		out.segments += int64(len(state.Segments))
		ms := make(map[int]int64)
		for _, shot := range state.Shots {
			ms[shot.SegmentIndex] += shot.DurationMs
		}
		for _, seg := range state.Segments {
			if seg.VideoResourceID != "" {
				continue
			}
			if inProgress(model.DramaJobSegmentVideo, seg.ID, seg.VideoStatus) {
				out.InProgress++
				continue
			}
			if !dramaPromptReady(seg) {
				if inProgress(model.DramaJobSegmentPrompt, seg.ID, seg.PromptStatus) {
					out.InProgress++
				} else if seg.PromptStatus == model.DramaPromptConflict || seg.PromptStatus == model.DramaPromptReview {
					out.Unresolved++
				} else {
					out.Prompts++
					out.work = append(out.work, dramaRemainingItem{"text", p.Settings.Models.textFor(DramaStepPrompt), 0})
				}
			}
			duration := ms[seg.SegmentIndex]
			if duration <= 0 {
				out.Unresolved++
				continue
			}
			out.Videos++
			out.work = append(out.work, dramaRemainingItem{"video", segmentVideoChoice(seg, p.Settings.Models.Video), duration})
		}
	}
	if len(states) == 0 {
		out.Unresolved++
	}
	// Use cost inputs, never worker timestamps, job progress or the balance.
	out.Version = dramaPreviewHash([]any{p.Settings, p.WordCount, out.segments, out, out.work})
	return out
}

func (p *DramaRemainingEstimate) lines(settings DramaSettings, videos map[string]dramaVideoProfile) ([]dramaSampleLine, error) {
	var lines []dramaSampleLine
	positions := make(map[dramaSample]int)
	var total int
	for _, item := range p.work {
		sample := dramaSample{kind: item.Kind, choice: item.Model}
		if item.Kind == "video" {
			profile, found := videos[item.Model.ModelKey]
			if !found {
				return nil, BadAuthRequest("当前目录未提供视频模型「" + item.Model.ModelKey + "」")
			}
			if item.DurationMs > int64(profile.maxSeconds())*1000 {
				return nil, BadAuthRequest("有剧情段超过所选视频模型的时长上限，请检查分镜")
			}
			seconds, err := settings.Storyboard.SegmentLimits(profile.Durations).RequestSeconds(item.DurationMs, profile.Durations)
			if err != nil {
				return nil, err
			}
			sample.seconds = seconds
			total += seconds
		}
		if pos, ok := positions[sample]; ok {
			lines[pos].count++
			continue
		}
		positions[sample] = len(lines)
		lines = append(lines, dramaSampleLine{dramaSample: sample, count: 1, divisor: 1})
	}
	p.Seconds = total
	return lines, nil
}

type dramaPlanningQuote struct {
	value DramaRemainingEstimate
	at    time.Time
}

func (p *dramaEstimatePrices) remember(project string, value DramaRemainingEstimate, now time.Time) {
	value.work = nil
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.projects == nil || len(p.projects) >= 16 {
		p.projects = make(map[string]dramaPlanningQuote)
	}
	p.projects[project] = dramaPlanningQuote{value, now}
}

func (p *dramaEstimatePrices) recent(project, version string, now time.Time) (dramaPlanningQuote, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	q, ok := p.projects[project]
	return q, ok && q.value.Version == version && now.Before(q.at.Add(dramaEstimateTTL))
}

// Agent tools do not receive a browser cookie. Share only the owner's latest
// matching personal project estimate, never the catalog, budget grant or inputs.
func (s *Service) agentDramaRemainingEstimate(owner, project string, plan *DramaRemainingEstimate) *DramaRemainingEstimate {
	if plan == nil {
		return nil
	}
	now := time.Now()
	cache := &s.studioDramaCatalog
	cache.Lock()
	entries := cache.entries
	cache.Unlock()
	var best dramaPlanningQuote
	for _, entry := range entries {
		if entry.scope.user != owner || entry.prices == nil || !now.Before(entry.freshUntil) {
			continue
		}
		if q, ok := entry.prices.recent(project, plan.Version, now); ok && q.at.After(best.at) {
			best = q
		}
	}
	if !best.at.IsZero() {
		return &best.value
	}
	return plan
}

func (s *Service) StudioDramaRemainingEstimate(ctx context.Context, session platformclient.SessionContext, user, project, version string) (*DramaRemainingEstimate, *platformclient.Response, error) {
	summary, err := s.DramaSummary(user, project)
	if err != nil {
		return nil, nil, err
	}
	p := summary.Production
	plan := p.RemainingEstimate
	if plan == nil || version != plan.Version {
		return nil, nil, NewAppError(http.StatusConflict, "制作内容已更新，请刷新作品后查看估价")
	}
	if len(plan.work) == 0 {
		return plan, nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	samples := make([]dramaSample, 0, len(plan.work))
	for _, item := range plan.work {
		samples = append(samples, dramaSample{kind: item.Kind, choice: item.Model})
	}
	entry, response, err := s.dramaEstimateCatalog(ctx, session, user, samples)
	if err != nil {
		return nil, response, err
	}
	now := time.Now()
	if q, ok := entry.prices.recent(project, version, now); ok {
		return &q.value, response, nil
	}
	lines, err := plan.lines(p.Settings, entry.videos)
	if err != nil {
		return nil, response, err
	}
	for i, line := range lines {
		if line.kind == "text" {
			lines[i].inputTokens = dramaSampleInputTokens(p.WordCount, plan.segments)
		}
	}
	result, response, err := s.priceDramaSamples(ctx, session, user, p.Settings, DramaEstimate{}, response, entry.prices, lines)
	if err != nil {
		return nil, response, err
	}
	plan.Breakdown = result.Breakdown
	plan.AsOf = now.UTC().Format(time.RFC3339)
	if plan.Breakdown == nil {
		plan.Note, _, _ = strings.Cut(result.Note, "；")
		return plan, response, nil
	}
	plan.Note = "仅估算已知缺项，不含已完成、排队和运行中的任务。文字按篇幅和输出样本估算，视频参考素材可能影响报价。提交前按实际请求核价。"
	entry.prices.remember(project, *plan, now)
	return plan, response, nil
}
