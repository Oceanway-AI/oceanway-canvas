package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platformintegration"
)

// Resolve fixed, owned Resources through the original material authority. Only
// verified pixels enter the encrypted execution body and its stable fingerprint.
func (s *Service) studioTextBodyWithMaterials(ctx context.Context, userID string, materials *platformclient.Materials, req CreateTaskRequest, selected platformintegration.ModelSelection) ([]byte, error) {
	return s.studioTextBodyForRun(ctx, userID, "", materials, req, selected)
}

func (s *Service) studioTextBodyForRun(ctx context.Context, userID, runID string, materials *platformclient.Materials, req CreateTaskRequest, selected platformintegration.ModelSelection) ([]byte, error) {
	raw, err := json.Marshal(req.Input)
	if err != nil {
		return nil, BadAuthRequest("文本输入无效")
	}
	var input canvasGenerationInput
	if json.Unmarshal(raw, &input) != nil {
		return nil, BadAuthRequest("文本输入无效")
	}
	if len(input.ReferenceImages) == 0 {
		return studioTextBody(req, selected)
	}
	capability := selected.TextCapability
	if selected.ImagePolicyRequired && selected.ImageInputPolicy == nil {
		return nil, BadAuthRequest("平台图片输入限额缺失或无效，请重新读取模型详情")
	}
	if _, err := studioImageReferences(selected.ImageInputPolicy, capability); err != nil {
		return nil, err
	}
	if capability != nil && len(input.ReferenceImages) > capability.MaxImages {
		return nil, BadAuthRequest("参考图片超过平台模型声明的能力")
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	images := make(map[string]string, len(input.ReferenceImages))
	var lastVideo studioVideoOriginal
	totalBytes := 0
	for _, reference := range input.ReferenceImages {
		id, ok := strings.CutPrefix(reference.StorageKey, "resource:")
		if !ok || id == "" || reference.URL != "" || reference.DataURL != "" {
			return nil, BadAuthRequest("参考图片必须使用已保存的账号资源")
		}
		if images[reference.StorageKey] != "" {
			continue
		}
		id, view, derived := strings.Cut(id, "#")
		resource, err := s.StudioResource(ctx, userID, id)
		if err != nil {
			return nil, err
		}
		var data []byte
		if derived {
			if runID == "" || input.AgentRequests == nil || !validVideoSource(resource) {
				return nil, BadAuthRequest("视频观察只能由授权的 Studio 助手调用")
			}
			span, index, parseErr := parseVideoView(view, resource.DurationMs)
			if parseErr != nil {
				return nil, parseErr
			}
			frames, err := s.videoObservations(ctx, userID, runID, resource, span, materials, &lastVideo)
			if err != nil {
				return nil, err
			}
			if index >= len(frames) || frames[index].view(span, index) != view {
				return nil, BadAuthRequest("画面版本已变化，请按原时间点重新观察")
			}
			data = frames[index].jpeg
		} else {
			if !strings.HasPrefix(resource.MimeType, "image/") {
				return nil, BadAuthRequest("图片资源类型无效")
			}
			if err := studioImageSourceLimit(selected.ImageInputPolicy, resource.Size); err != nil {
				return nil, err
			}
			data, err = s.studioVisionOriginal(ctx, userID, materials, resource)
			if err != nil {
				return nil, err
			}
		}
		if err := studioImageSourceLimit(selected.ImageInputPolicy, int64(len(data))); err != nil {
			return nil, err
		}
		mime := http.DetectContentType(data)
		switch mime {
		case "image/png", "image/jpeg", "image/webp", "image/gif":
		default:
			return nil, BadAuthRequest("图片编码暂不支持文本模型输入")
		}
		if capability != nil {
			compressed := compressImageForTextModel(data, mime, capability.MaxImageBytes)
			if compressed.Compressed {
				data, mime = compressed.Data, compressed.MIME
			}
			if int64(len(data)) > capability.MaxImageBytes {
				return nil, BadAuthRequest("图片超过平台模型单图大小限制")
			}
		}
		pixels := dataURL(mime, data)
		totalBytes += len(pixels)
		if err := studioImageRequestLimit(selected.ImageInputPolicy, int64(totalBytes), 1); err != nil {
			return nil, err
		}
		images[reference.StorageKey] = pixels
	}
	body, err := studioTextBodyWithImages(req, selected, images)
	if err == nil {
		if err = studioImageRequestLimit(selected.ImageInputPolicy, int64(totalBytes), int64(len(body))); err != nil {
			return nil, err
		}
	}
	return body, err
}

// Both stills and video observations use the same immutable original and access checks.
func (s *Service) studioVisionOriginal(ctx context.Context, userID string, materials *platformclient.Materials, resource *model.Resource) ([]byte, error) {
	id := resource.ID
	pin, err := s.repo.WithContext(ctx).StudioMaterialReference(userID, id)
	if err != nil || pin.BindingID == "" {
		return nil, NotFound("素材资源没有可用的固定素材引用")
	}
	// Download the bound original for verified inline pixels. The signed
	// download ticket stays on this server and is never sent to the model.
	access, err := materials.Access(ctx, platformclient.AccessRequest{Items: []platformclient.AccessItem{{ItemID: id, AssetID: pin.AssetID, VersionID: pin.VersionID, BindingID: pin.BindingID, Purpose: "download", Variant: "original"}}})
	if err != nil {
		return nil, studioMaterialError(err)
	}
	if len(access.Data.Results) != 1 {
		return nil, NewAppError(502, "素材访问响应不完整")
	}
	item := access.Data.Results[0]
	if item.Status != "ready" {
		failure := studioMaterialAccessFailure(item.Error)
		return nil, NewAppError(failure.Code, failure.Message)
	}
	if item.ItemID != id || item.AssetID != pin.AssetID || item.VersionID != pin.VersionID || item.FileID != pin.FileID || item.ActualVariant != "original" || item.Revision == "" {
		return nil, NewAppError(502, "原件版本与已采用的素材不一致")
	}
	address, _, _, err := studioMaterialAddress(item, time.Now(), false)
	if err != nil {
		return nil, err
	}
	if _, err := ValidateOutboundURL(address); err != nil {
		return nil, NewAppError(502, "素材访问地址不可用")
	}
	// Access has just been authorized. Only immutable verified content may be
	// reused, and neither access tickets nor signed URLs go into the cache.
	key := visionOriginalKey{userID, id, pin.VersionID, pin.FileID, item.Revision, pin.SHA256, resource.Size}
	if key.digest == "" {
		return downloadVisionOriginal(ctx, address, key)
	}
	s.initReadCaches()
	return s.visionOriginalCache.Get(ctx, key, func(ctx context.Context) ([]byte, int, error) {
		data, err := downloadVisionOriginal(ctx, address, key)
		return data, len(data), err
	})
}

type visionOriginalKey struct {
	owner, resource, version, file, revision, digest string
	size                                             int64
}

func downloadVisionOriginal(ctx context.Context, url string, key visionOriginalKey) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, NewAppError(502, "素材访问地址无效")
	}
	client := OutboundHTTPClient(30 * time.Second)
	for attempt := 0; ; attempt++ {
		response, err := client.Do(request.Clone(ctx))
		if err != nil {
			if attempt == 0 && ctx.Err() == nil {
				continue
			}
			return nil, NewAppError(502, "下载素材原件失败")
		}
		if response.StatusCode != http.StatusOK {
			response.Body.Close()
			if attempt == 0 && response.StatusCode >= 500 && ctx.Err() == nil {
				continue
			}
			return nil, NewAppError(502, fmt.Sprintf("素材原件下载返回 HTTP %d", response.StatusCode))
		}
		data, readErr := io.ReadAll(io.LimitReader(response.Body, key.size+1))
		response.Body.Close()
		if readErr != nil || int64(len(data)) < key.size {
			if attempt == 0 && ctx.Err() == nil {
				continue
			}
			return nil, NewAppError(502, fmt.Sprintf("素材原件读取中断，收到 %d/%d 字节", len(data), key.size))
		}
		if len(data) == 0 || int64(len(data)) != key.size || key.digest != "" && fmt.Sprintf("%x", sha256.Sum256(data)) != key.digest {
			return nil, NewAppError(502, "素材文件与固定素材版本不匹配")
		}
		return data, nil
	}
}
