package app

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/model"
)

type videoInspectionArgs struct {
	Overview bool    `json:"videoOverview"`
	From     int64   `json:"fromMs"`
	Until    int64   `json:"untilMs"`
	Times    []int64 `json:"frameTimesMs"`
}

func (a videoInspectionArgs) requested() bool {
	return a.Overview || a.From != 0 || a.Until != 0 || a.Times != nil
}

// Until == 0 identifies a single full-resolution observation, not a cut.
type videoSpan struct{ From, Until int64 }
type videoViewKey struct {
	UserID, RunID, ResourceID string
	Span                      videoSpan
}
type videoObservation struct {
	jpeg          []byte
	width, height int
	times, cuts   []int64
}

func validVideoSource(r *model.Resource) bool {
	return r != nil && r.Status == model.ResourceStatusReady && r.Provider == "platform" && strings.HasPrefix(r.MimeType, "video/") && r.Size > 0 && r.Size <= 256<<20 && r.DurationMs > 0
}

func (s videoSpan) valid(duration int64) bool {
	return s.From >= 0 && s.From < duration && (s.Until == 0 || s.Until > s.From && s.Until <= duration && s.Until-s.From <= 120000)
}

func (o videoObservation) view(span videoSpan, index int) string {
	sum := sha256.Sum256(o.jpeg)
	return fmt.Sprintf("frame1:%d:%d:%d:%x", span.From, span.Until, index, sum[:16])
}

func parseVideoView(view string, duration int64) (videoSpan, int, error) {
	var span videoSpan
	var i int
	var digest string
	_, err := fmt.Sscanf(view, "frame1:%d:%d:%d:%s", &span.From, &span.Until, &i, &digest)
	if err != nil || !span.valid(duration) || i < 0 || i >= cloudAgentMaxImagesPerInspection || len(digest) != 32 {
		return span, 0, BadAuthRequest("视频画面引用无效")
	}
	return span, i, nil
}

func (a videoInspectionArgs) spans(duration int64) ([]videoSpan, error) {
	if a.Overview && a.Times == nil {
		if a.Until == 0 {
			a.Until = duration
		}
		span := videoSpan{a.From, a.Until}
		if !span.valid(duration) {
			return nil, BadAuthRequest("总览须在片内，单次最多观察120秒，请用 fromMs、untilMs 分次查看")
		}
		return []videoSpan{span}, nil
	}
	if a.Overview || a.From != 0 || a.Until != 0 || len(a.Times) == 0 || len(a.Times) > cloudAgentMaxImagesPerInspection {
		return nil, BadAuthRequest("总览与原尺寸帧需分开查看；单帧时间使用 frameTimesMs 数组")
	}
	seen := map[int64]bool{}
	spans := make([]videoSpan, 0, len(a.Times))
	for _, ms := range a.Times {
		span := videoSpan{From: ms}
		if !span.valid(duration) || seen[ms] {
			return nil, BadAuthRequest("时间点须在视频范围内且不能重复")
		}
		seen[ms] = true
		spans = append(spans, span)
	}
	return spans, nil
}

// Reuse at most one pinned download within one authenticated request.
type studioVideoOriginal struct {
	resourceID string
	data       []byte
	requested  []videoSpan
	frames     map[videoSpan]videoObservation
}

// The only durable pointer is a versioned recipe. Cache eviction or a worker
// restart re-renders from the pinned original under the same run authorization.
func (s *Service) videoObservations(ctx context.Context, userID, runID string, r *model.Resource, span videoSpan, materials *platformclient.Materials, source *studioVideoOriginal) ([]videoObservation, error) {
	s.initReadCaches()
	return s.videoObservationCache.Get(ctx, videoViewKey{userID, runID, r.ID, span}, func(ctx context.Context) ([]videoObservation, int, error) {
		if source.resourceID != r.ID || source.data == nil {
			data, err := s.studioVisionOriginal(ctx, userID, materials, r)
			if err != nil {
				return nil, 0, err
			}
			source.resourceID, source.data, source.frames = r.ID, data, nil
		}
		if span.Until == 0 && len(source.requested) > 1 {
			if source.frames == nil {
				batch, err := renderVideoKeyframes(ctx, source.data, source.requested)
				if err != nil {
					return nil, 0, err
				}
				source.frames = batch
			}
			if v, ok := source.frames[span]; ok {
				return []videoObservation{v}, len(v.jpeg), nil
			}
		}
		views, err := renderVideoObservations(ctx, source.data, span)
		size := 0
		for _, v := range views {
			size += len(v.jpeg)
		}
		return views, size, err
	})
}

func (s *Service) prepareVideoInspection(userID string, state *cloudAgentRuntime, ref map[string]any, args videoInspectionArgs, purpose string, pendingLimit int) (any, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	key := stringValue(ref["storageKey"])
	r, err := s.StudioResource(ctx, userID, strings.TrimPrefix(key, "resource:"))
	if err != nil {
		return nil, err
	}
	if !validVideoSource(r) {
		return nil, BadAuthRequest("需要有时长的已就绪平台视频（单次观察源文件上限 256 MiB）")
	}
	spans, err := args.spans(r.DurationMs)
	if err != nil {
		return nil, err
	}
	policy := state.Request.PlatformImageInputPolicy
	check := func(n int) error {
		if n+state.cloudAgentImageInspectionCalls() > state.imageObservationLimit() || pendingLimit > 0 && len(state.PendingImageInspections)+n > pendingLimit {
			return BadAuthRequest("图像预算不足，请减少时间点或缩小总览范围，按剩余观察次数安排")
		}
		return studioImageInspectionBudget(policy, n, state.cloudAgentImageInspectionCalls())
	}
	if err := check(len(spans)); err != nil {
		return nil, err
	}
	root, err := s.repo.WithContext(ctx).StudioExecution(userID, state.RuntimeRunID)
	if err != nil || root.State != "agent" || root.Released {
		return nil, BadAuthRequest("视频观察需要当前运行的助手授权")
	}
	auth, err := s.decryptSettingSecret(root.AuthorizationEncrypted)
	if err != nil {
		return nil, err
	}
	materials := s.studioPlatform.Client.WorkerMaterials(platformclient.MaterialContext{ExecutionAuthorization: auth})
	original := studioVideoOriginal{requested: spans}
	var inspections []cloudAgentImageInspection
	var receipts []map[string]any
	for _, span := range spans {
		views, err := s.videoObservations(ctx, userID, state.RuntimeRunID, r, span, materials, &original)
		if err != nil {
			return nil, err
		}
		if err := check(len(views) + len(inspections)); err != nil {
			return nil, err
		}
		for index, v := range views {
			if err := studioImageSourceLimit(policy, int64(len(v.jpeg))); err != nil {
				return nil, err
			}
			receipt := map[string]any{
				"nodeId": ref["id"], "purpose": purpose, "sourceVersion": creationHash(key)[:24], "durationMs": r.DurationMs,
				"width": v.width, "height": v.height, "mimeType": "image/jpeg", "bytes": len(v.jpeg), "sampleTimesMs": v.times,
			}
			if args.Overview {
				receipt["videoOverview"], receipt["fromMs"], receipt["untilMs"], receipt["page"] = true, span.From, span.Until, index+1
				receipt["changeCandidatesMs"] = v.cuts
				receipt["note"] = "从左到右逐行，数字是原片毫秒。变化候选只用于定位，不规定分段；这是画面抽样，不含声音。"
			} else {
				receipt["requestedMs"] = span.From
			}
			receipts = append(receipts, receipt)
			inspections = append(inspections, state.inspectionReceipt(receipt, key+"#"+v.view(span, index), purpose, len(views)+len(spans)-1))
		}
	}
	if len(inspections) == 1 {
		return inspections[0], nil
	}
	return cloudAgentImageInspectionBatch{Receipt: map[string]any{"images": receipts, "purpose": purpose, "remainingImages": receipts[0]["remainingImages"]}, Inspections: inspections}, nil
}
