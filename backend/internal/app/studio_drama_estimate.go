package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"strconv"
	"strings"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"golang.org/x/sync/errgroup"
	"yingce/backend/internal/platformintegration"
)

type dramaSample struct {
	kind    string
	choice  DramaModelChoice
	seconds int
}

func (row dramaSample) modelType() string {
	if row.kind == "video" || row.kind == "text" {
		return row.kind
	}
	return "image"
}
func (row dramaSample) key() string { return row.modelType() + ":" + row.choice.ModelKey }

type dramaSampleLine struct {
	dramaSample
	count, first, divisor int
	inputTokens           int64
}
type dramaSampleResult struct {
	amount               *big.Rat
	unavailable, missing string
	response             platformclient.Response
}

// The input is read once per stage, divided among its planning batches,
// episodes or segments. The output allowance still applies to each call.
func dramaSampleInputTokens(words int, calls int64) int64 {
	return 1 + (int64(max(1, words))-1)/(4*max(1, calls))
}

// The creation estimate uses one common sample per kind. Once there is a
// storyboard the same calculator receives actual counts and requested durations.
func (s *Service) studioPriceDramaEstimate(ctx context.Context, session platformclient.SessionContext, user string, req DramaEstimateRequest, settings DramaSettings, profile dramaVideoProfile, estimate DramaEstimate, response *platformclient.Response, prices *dramaEstimatePrices) (DramaEstimate, *platformclient.Response, error) {
	segments := estimate.Videos / estimate.Episodes
	seconds, err := settings.Storyboard.SegmentLimits(profile.Durations).TargetRequestSeconds(profile.Durations)
	if err != nil {
		return estimate, response, err
	}
	planCalls := max(0, estimate.TextCalls-1-estimate.Episodes*(1+segments))
	words := max(req.WordCount, max(req.ChapterCount, 1)*1000)
	estimate.SampleVideoSeconds = seconds
	var lines []dramaSampleLine
	for _, stage := range []struct {
		step         string
		calls, first int
	}{
		{DramaStepBible, 1, 1}, {DramaStepPlan, planCalls, 0}, {DramaStepScript, estimate.Episodes, 1}, {DramaStepPrompt, estimate.Videos, segments},
	} {
		if stage.calls > 0 {
			lines = append(lines, dramaSampleLine{dramaSample: dramaSample{"text", settings.Models.textFor(stage.step), 0}, count: stage.calls, first: stage.first, divisor: 1, inputTokens: dramaSampleInputTokens(words, int64(stage.calls))})
		}
	}
	for _, kind := range []string{"character", "prop", "scene"} {
		lines = append(lines, dramaSampleLine{dramaSample: dramaSample{kind, settings.Models.imageFor(kind), 0}, count: estimate.Images, first: estimate.Images, divisor: 3})
	}
	lines = append(lines, dramaSampleLine{dramaSample: dramaSample{"video", settings.Models.Video, seconds}, count: estimate.Videos, first: segments, divisor: 1})
	return s.priceDramaSamples(ctx, session, user, settings, estimate, response, prices, lines)
}

func (s *Service) dramaSampleDetail(ctx context.Context, session platformclient.SessionContext, choice DramaModelChoice, kind string, response *platformclient.Response) (platformclient.ModelDetail, error) {
	rows, _, err := studioReadCatalogSummaries(platformclient.ModelSummaryQuery{ModelType: kind, Query: choice.ModelKey, Limit: 50}, func(q platformclient.ModelSummaryQuery) (platformclient.Result[platformclient.ModelSummaryPage], error) {
		page, err := s.studioGateway(ctx).Client.ModelSummaries(ctx, session, q)
		page.Response.AppendCookies(response.Header)
		return page, err
	}, func(row platformclient.ModelSummary) bool { return row.ModelName == choice.ModelKey })
	if err != nil {
		return platformclient.ModelDetail{}, studioCatalogError(err)
	}
	if len(rows) != 1 {
		return platformclient.ModelDetail{}, BadAuthRequest("所选模型不在当前平台目录内")
	}
	return s.dramaVersionedDetail(ctx, session, studioSummaryDetailQuery(rows[0], ""), response)
}

func (s *Service) dramaVersionedDetail(ctx context.Context, session platformclient.SessionContext, q platformclient.ModelDetailQuery, response *platformclient.Response) (platformclient.ModelDetail, error) {
	detail, err := s.studioGateway(ctx).Client.ModelDetail(ctx, session, q)
	detail.Response.AppendCookies(response.Header)
	if err != nil {
		return platformclient.ModelDetail{}, studioCatalogError(err)
	}
	if err := studioValidateCatalogDetail(detail.Data, q); err != nil {
		return platformclient.ModelDetail{}, err
	}

	return detail.Data, nil
}

func (s *Service) priceDramaSamples(ctx context.Context, session platformclient.SessionContext, user string, settings DramaSettings, estimate DramaEstimate, response *platformclient.Response, prices *dramaEstimatePrices, lines []dramaSampleLine) (DramaEstimate, *platformclient.Response, error) {
	ctx = s.domainContext(ctx, "drama")
	if response == nil {
		response = &platformclient.Response{Header: make(http.Header)}
	}
	if response.Header == nil {
		response.Header = make(http.Header)
	}
	// A complete catalog already contains versioned schemas and prices. Read
	// only missing detail records. Resolve each model once, even across scenes.
	details := make(map[string]platformclient.ModelDetail)
	media := make(map[string]studioDramaMediaModel)
	for _, line := range lines {
		choice, kind, key := line.choice, line.modelType(), line.key()
		if choice.ChannelID != StudioPlatformChannelID || choice.LogicalModelID != "" || choice.ModelKey == "" {
			return estimate, response, BadAuthRequest("请选择当前平台目录内的模型")
		}
		if _, seen := details[key]; seen {
			continue
		}
		d, err := prices.model(key, func() (platformclient.ModelDetail, error) {
			return s.dramaSampleDetail(ctx, session, choice, kind, response)
		})
		if err != nil {
			return estimate, response, err
		}
		details[key] = d
		if kind != "text" {
			if m, err := studioDramaMediaFromDetail(d); err == nil {
				media[key] = m
			}
		}
	}
	results := make([]dramaSampleResult, len(lines))
	group, work := errgroup.WithContext(ctx)
	group.SetLimit(4)
	for i, line := range lines {
		d := details[line.key()]
		r := &results[i]
		if line.kind == "text" {
			amount, ok := studioDramaTextPrice(d.Model.Price, line.inputTokens, 4096)
			if !ok {
				r.missing = "文本模型「" + d.Model.ModelName + "」"
			} else {
				r.amount = amount
			}
			continue
		}
		label := "图片模型「" + d.Model.ModelName + "」"
		if line.kind == "video" {
			label = "视频模型「" + d.Model.ModelName + "」"
		}
		m, ok := media[line.key()]
		if !ok {
			r.unavailable = label
			continue
		}
		cfg := map[string]any{"channelId": StudioPlatformChannelID, "model": d.Model.ModelName}
		if line.kind == "video" {
			profile, err := studioDramaVideoProfile(m, d.Model.ModelName)
			if err != nil {
				r.unavailable = label
				continue
			}
			screen := profile.screen(settings.AspectRatio, profile.effectiveResolution(settings.VideoResolution))
			if screen.Issue != "" {
				r.missing = screen.Issue
				continue
			}
			cfg["videoSeconds"] = strconv.Itoa(line.seconds)
			cfg["videoGenerateAudio"] = strconv.FormatBool(settings.generateAudio(profile.GenerateAudio))
			screen.apply(cfg)
		} else {
			spec, err := CapabilitySpecFromModelCapabilityConfig(&m.Caps, "image")
			if err != nil {
				r.missing = "图片规格"
				continue
			}
			if size, ok := spec.Options["/size"]; ok && spec.ImageSize != nil && spec.ImageSize.Parameter == "size" {
				spec.Options["size"] = size
			}
			ratio := (&dramaRun{settings: settings}).castImageRatio(line.kind)
			image := dramaImageRequestForSpec(spec, m.Defaults, ratio, settings.Assets.ResolutionFor(line.kind))
			if image.Issue != "" {
				r.missing = image.Issue
				continue
			}
			cfg["count"] = "1"
			image.apply(cfg)
		}
		group.Go(func() error {
			r.response.Header = make(http.Header)
			amount, ok, err := s.studioDramaMediaEstimate(work, session, user, d, m, cfg, &r.response, prices)
			if err != nil {
				return err
			}
			if !ok {
				r.missing = label + "的所选规格"
			} else {
				r.amount = amount
			}
			return nil
		})
	}
	err := group.Wait()
	for i := range results {
		results[i].response.AppendCookies(response.Header)
	}
	if err != nil {
		return estimate, response, err
	}
	var missing, unavailable []string
	total, sample := new(big.Rat), new(big.Rat)
	parts := map[string]*big.Rat{"text": new(big.Rat), "image": new(big.Rat), "video": new(big.Rat)}
	for i, line := range lines {
		r := results[i]
		if r.unavailable != "" {
			unavailable = append(unavailable, r.unavailable)
			continue
		}
		if r.missing != "" {
			missing = append(missing, r.missing)
			continue
		}
		cost := new(big.Rat).Mul(r.amount, big.NewRat(int64(line.count), int64(line.divisor)))
		parts[line.modelType()].Add(parts[line.modelType()], cost)
		total.Add(total, cost)
		sample.Add(sample, new(big.Rat).Mul(r.amount, big.NewRat(int64(line.first), int64(line.divisor))))
	}
	if len(unavailable) > 0 {
		estimate.Note = "以下模型暂不可用于 Drama 制作，无法完整估价：" + strings.Join(uniqueStrings(unavailable), "、") + "；请更换可用模型或等待平台开放。手动填写预算不能解决，可先保存草稿并手工编辑"
		return estimate, response, nil
	}
	if len(missing) > 0 {
		estimate.Note = "尚无法完整估价：" + strings.Join(uniqueStrings(missing), "、") + "；请手动填写预算上限"
		return estimate, response, nil
	}
	minAmount, minOK := studioDramaEstimateMicrocredits(new(big.Rat).Mul(total, big.NewRat(9, 10)))
	maxAmount, maxOK := studioDramaEstimateMicrocredits(new(big.Rat).Mul(total, big.NewRat(14, 10)))
	sampleAmount, sampleOK := studioDramaEstimateMicrocredits(sample)
	if !minOK || !maxOK || !sampleOK {
		estimate.Note = "预计费用超出可填写范围，请缩小制作范围"
		return estimate, response, nil
	}
	estimate.Breakdown = &DramaCostBreakdown{Text: dramaPointString(parts["text"]), Images: dramaPointString(parts["image"]), Videos: dramaPointString(parts["video"]), Total: dramaPointString(total)}
	estimate.Priced, estimate.MinMicrocredits, estimate.MaxMicrocredits, estimate.SampleMicrocredit = true, minAmount, maxAmount, sampleAmount
	estimate.Note = "按当前模型和画面规格估算，区间含返工余量；文字输入按规划批次、集数和段数分摊，每次按 4096 输出 token 估算；视频按同型号、同输出规格的无参考素材样本估算，实际参考素材可能影响费用"
	return estimate, response, nil
}

func studioDramaEstimateMicrocredits(points *big.Rat) (int64, bool) {
	if points == nil || points.Sign() < 0 {
		return 0, false
	}
	scaled := new(big.Rat).Mul(points, big.NewRat(1_000_000, 1))
	amount, remainder := new(big.Int), new(big.Int)
	amount.QuoRem(scaled.Num(), scaled.Denom(), remainder)
	if remainder.Sign() > 0 {
		amount.Add(amount, big.NewInt(1))
	}
	// The wire amount is also a JavaScript integer in the native form.
	if !amount.IsInt64() || amount.Int64() > 9_007_199_254_740_991 {
		return 0, false
	}
	return amount.Int64(), true
}

func dramaPointString(n *big.Rat) string {
	return strings.TrimRight(strings.TrimRight(n.FloatString(6), "0"), ".")
}

func (s *Service) studioDramaMediaEstimate(ctx context.Context, session platformclient.SessionContext, user string, detail platformclient.ModelDetail, media studioDramaMediaModel, cfg map[string]any, response *platformclient.Response, cache *dramaEstimatePrices) (*big.Rat, bool, error) {
	for _, selected := range media.Variants {
		req := CreateTaskRequest{Type: "canvas_" + selected.Kind, Model: selected.Name, Prompt: "费用预估", Input: map[string]any{"mode": selected.Kind, "config": cfg}}
		body, err := s.studioDramaVariantBody(ctx, user, req, selected)
		if err != nil {
			continue
		}
		key := fmt.Sprintf("%s:%d:%s:%s:%s:%x", media.CapRevision, media.Connection, selected.Name, selected.ID, selected.Price.Version, sha256.Sum256(body))

		amount, err := cache.unit(ctx, key, func() (*big.Rat, error) {
			if amount, ok := studioDramaMediaDisplayPrice(detail.Model.Price, studioDramaMediaEstimateFacts(selected.Kind, body)); ok {
				return amount, nil
			}
			quote, err := s.studioGateway(ctx).Client.EstimateMediaPrice(ctx, session, platformclient.MediaPriceEstimateRequest{Model: selected.Name, VariantID: selected.ID, NativeRequest: body, ExpectedPriceVersion: selected.Price.Version, ExpectedCapabilityRevision: media.CapRevision, ExpectedConnectionRevision: media.Connection})
			quote.Response.AppendCookies(response.Header)
			if err != nil {
				return nil, studioCatalogError(err)
			}
			if quote.Data.Model != selected.Name || quote.Data.ModelType != selected.Kind || quote.Data.VariantID != selected.ID || quote.Data.PriceVersion != selected.Price.Version || quote.Data.CapabilityRevision != media.CapRevision || quote.Data.ConnectionRevision != media.Connection {
				return nil, NewAppError(http.StatusBadGateway, "平台估价与当前模型规格不一致")
			}
			if quote.Data.State == "available" && quote.Data.Points != nil && studioValidDecimal(*quote.Data.Points) {
				amount, ok := new(big.Rat).SetString(*quote.Data.Points)
				if ok {
					return amount, nil
				}
			}
			return nil, nil
		})
		return amount, amount != nil, err
	}
	return nil, false, nil
}

// These are facts from the validated sample request, not inferred token usage.
// Unsupported metering dimensions remain absent and require Platform preview.
func studioDramaMediaEstimateFacts(kind string, raw []byte) map[string]any {
	var body map[string]any
	if json.Unmarshal(raw, &body) != nil {
		return nil
	}
	facts := map[string]any{"call": 1, "requests": 1}
	copyValue := func(key string, paths ...string) {
		for _, path := range paths {
			if value, ok := platformintegration.NativeValue(body, path); ok {
				facts[key] = value
				return
			}
		}
	}
	copyValue("resolution", "/resolution", "/metadata/resolution")
	copyValue("aspect_ratio", "/aspect_ratio", "/ratio", "/metadata/aspect_ratio")
	copyValue("generate_audio", "/generate_audio", "/metadata/generate_audio", "/audio")
	copyValue("size", "/size")
	copyValue("quality", "/quality")
	if kind == "image" {
		facts["image_count"] = 1
		copyValue("image_count", "/n")
	} else if kind == "video" {
		copyValue("seconds", "/duration", "/seconds")
		facts["video_input"] = "none"
	}
	return facts
}
