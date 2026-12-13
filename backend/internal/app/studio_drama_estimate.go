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
	"yingce/backend/internal/platformintegration"
	"yingce/backend/internal/production"
)

// Work counts and the 0.9/1.4 range follow OAC. Published Platform prices are
// display estimates only; starting production still issues its own hard budget.
func (s *Service) studioPriceDramaEstimate(ctx context.Context, session platformclient.SessionContext, user string, req DramaEstimateRequest, settings DramaSettings, profile dramaVideoProfile, estimate DramaEstimate, response *platformclient.Response) (DramaEstimate, *platformclient.Response, error) {
	ctx = s.domainContext(ctx, "drama")
	if response == nil {
		response = &platformclient.Response{Header: make(http.Header)}
	}
	details := map[string]platformclient.ModelDetail{}
	mediaPrices := map[string]*big.Rat{}
	read := func(choice DramaModelChoice, kind string) (platformclient.ModelDetail, error) {
		if choice.ChannelID != StudioPlatformChannelID || choice.LogicalModelID != "" || choice.ModelKey == "" {
			return platformclient.ModelDetail{}, BadAuthRequest("请选择当前平台目录内的模型")
		}
		key := kind + ":" + choice.ModelKey
		if detail, ok := details[key]; ok {
			return detail, nil
		}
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
		q := studioSummaryDetailQuery(rows[0], "")
		detail, err := s.studioGateway(ctx).Client.ModelDetail(ctx, session, q)
		detail.Response.AppendCookies(response.Header)
		if err != nil {
			return platformclient.ModelDetail{}, studioCatalogError(err)
		}
		if err := studioValidateCatalogDetail(detail.Data, q); err != nil {
			return platformclient.ModelDetail{}, err
		}
		details[key] = detail.Data
		return detail.Data, nil
	}
	segments := estimate.Videos / estimate.Episodes
	planCalls := max(0, estimate.TextCalls-1-estimate.Episodes*(1+segments))
	total, sample := new(big.Rat), new(big.Rat)
	missing := []string{}
	unavailable := []string{}
	// The native quote uses 4096 output tokens as a sample. The imported text
	// length supplies the input sample; neither value changes generation limits.
	inputTokens := int64((max(req.WordCount, max(req.ChapterCount, 1)*1000) + 3) / 4)
	for _, stage := range []struct {
		step          string
		calls, sample int
	}{{DramaStepBible, 1, 1}, {DramaStepPlan, planCalls, 0}, {DramaStepScript, estimate.Episodes, 1}, {DramaStepPrompt, estimate.Videos, segments}} {
		if stage.calls == 0 {
			continue
		}
		detail, err := read(settings.Models.textFor(stage.step), "text")
		if err != nil {
			return estimate, response, err
		}
		price, ok := studioDramaTextPrice(detail.Model.Price, inputTokens, 4096)
		if !ok {
			missing = append(missing, "文本模型「"+detail.Model.ModelName+"」")
			continue
		}
		total.Add(total, new(big.Rat).Mul(price, big.NewRat(int64(stage.calls), 1)))
		sample.Add(sample, new(big.Rat).Mul(price, big.NewRat(int64(stage.sample), 1)))
	}
	imageSum := new(big.Rat)
	for _, kind := range []string{"character", "prop", "scene"} {
		detail, err := read(settings.Models.imageFor(kind), "image")
		if err != nil {
			return estimate, response, err
		}
		media, err := studioDramaMediaFromDetail(detail)
		if err != nil {
			unavailable = append(unavailable, "图片模型「"+detail.Model.ModelName+"」")
			continue
		}
		ratio := production.AssetImageRatio
		if kind == "character" {
			ratio = settings.Assets.CharacterRatio
		}
		spec, err := CapabilitySpecFromModelCapabilityConfig(&media.Caps, "image")
		if err != nil {
			missing = append(missing, "图片规格")
			continue
		}
		// Match dramaRun.imageRequest's native-pointer projection exactly.
		if size, ok := spec.Options["/size"]; ok && spec.ImageSize != nil && spec.ImageSize.Parameter == "size" {
			spec.Options["size"] = size
		}
		image := dramaImageRequestForSpec(spec, media.Defaults, ratio, settings.Assets.ResolutionFor(kind))
		if image.Issue != "" {
			missing = append(missing, image.Issue)
			continue
		}
		cfg := map[string]any{"channelId": StudioPlatformChannelID, "model": detail.Model.ModelName, "count": "1"}
		image.apply(cfg)
		price, ok, err := s.studioDramaMediaEstimate(ctx, session, user, detail, media, cfg, response, mediaPrices)
		if err != nil {
			return estimate, response, err
		}
		if !ok {
			missing = append(missing, "图片模型「"+detail.Model.ModelName+"」的所选规格")
			continue
		}
		imageSum.Add(imageSum, price)
	}
	imageSum.Mul(imageSum, big.NewRat(int64(estimate.Images), 3))
	total.Add(total, imageSum)
	sample.Add(sample, imageSum)
	detail, err := read(settings.Models.Video, "video")
	if err != nil {
		return estimate, response, err
	}
	media, err := studioDramaMediaFromDetail(detail)
	if err != nil {
		unavailable = append(unavailable, "视频模型「"+detail.Model.ModelName+"」")
	} else {
		seconds, _ := settings.Storyboard.SegmentLimits(profile.Durations).TargetRequestSeconds(profile.Durations)
		cfg := map[string]any{"channelId": StudioPlatformChannelID, "model": detail.Model.ModelName, "videoSeconds": strconv.Itoa(seconds), "videoGenerateAudio": strconv.FormatBool(settings.generateAudio(profile.GenerateAudio))}
		screen := profile.screen(settings.AspectRatio, profile.effectiveResolution(settings.VideoResolution))
		if screen.Issue != "" {
			missing = append(missing, screen.Issue)
		} else {
			screen.apply(cfg)
			price, ok, err := s.studioDramaMediaEstimate(ctx, session, user, detail, media, cfg, response, mediaPrices)
			if err != nil {
				return estimate, response, err
			}
			if !ok {
				missing = append(missing, "视频模型「"+detail.Model.ModelName+"」的所选规格")
			} else {
				total.Add(total, new(big.Rat).Mul(price, big.NewRat(int64(estimate.Videos), 1)))
				sample.Add(sample, new(big.Rat).Mul(price, big.NewRat(int64(segments), 1)))
			}
		}
	}
	// An unpublished generation contract cannot be repaired by a manual budget.
	// One model may serve several asset roles; report it only once.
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
	estimate.Priced, estimate.MinMicrocredits, estimate.MaxMicrocredits, estimate.SampleMicrocredit = true, minAmount, maxAmount, sampleAmount
	estimate.Note = "按当前模型和画面规格估算，区间含返工余量；文本每次按所选篇幅及 4096 输出 token 估算，不限制实际输出；视频按同型号、同输出规格的无参考素材样本估算，实际参考素材可能影响费用"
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

func (s *Service) studioDramaMediaEstimate(ctx context.Context, session platformclient.SessionContext, user string, detail platformclient.ModelDetail, media studioDramaMediaModel, cfg map[string]any, response *platformclient.Response, cache map[string]*big.Rat) (*big.Rat, bool, error) {
	for _, selected := range media.Variants {
		req := CreateTaskRequest{Type: "canvas_" + selected.Kind, Model: selected.Name, Prompt: "费用预估", Input: map[string]any{"mode": selected.Kind, "config": cfg}}
		body, err := s.studioDramaVariantBody(ctx, user, req, selected)
		if err != nil {
			continue
		}
		key := fmt.Sprintf("%s:%s:%s:%x", selected.Name, selected.ID, selected.Price.Version, sha256.Sum256(body))
		if amount, found := cache[key]; found {
			return new(big.Rat).Set(amount), true, nil
		}
		if amount, ok := studioDramaMediaDisplayPrice(detail.Model.Price, studioDramaMediaEstimateFacts(selected.Kind, body)); ok {
			cache[key] = new(big.Rat).Set(amount)
			return amount, true, nil
		}
		quote, err := s.studioGateway(ctx).Client.EstimateMediaPrice(ctx, session, platformclient.MediaPriceEstimateRequest{Model: selected.Name, VariantID: selected.ID, NativeRequest: body, ExpectedPriceVersion: selected.Price.Version, ExpectedCapabilityRevision: media.CapRevision, ExpectedConnectionRevision: media.Connection})
		quote.Response.AppendCookies(response.Header)
		if err != nil {
			return nil, false, studioCatalogError(err)
		}
		if quote.Data.Model != selected.Name || quote.Data.ModelType != selected.Kind || quote.Data.VariantID != selected.ID || quote.Data.PriceVersion != selected.Price.Version || quote.Data.CapabilityRevision != media.CapRevision || quote.Data.ConnectionRevision != media.Connection {
			return nil, false, NewAppError(http.StatusBadGateway, "平台估价与当前模型规格不一致")
		}
		if quote.Data.State == "available" && quote.Data.Points != nil && studioValidDecimal(*quote.Data.Points) {
			amount, ok := new(big.Rat).SetString(*quote.Data.Points)
			if ok {
				cache[key] = new(big.Rat).Set(amount)
			}
			return amount, ok, nil
		}
		return nil, false, nil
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
