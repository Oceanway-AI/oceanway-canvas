package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"github.com/google/uuid"
	"yingce/backend/internal/model"
)

// Background processing consumes the owner's existing revocable material grant.
func (s *Service) studioInternalMaterials(ctx context.Context, owner string) (*platformclient.Materials, error) {
	row, err := s.repo.WithContext(ctx).LatestStudioMaterialAuthority(owner)
	if s.sites != nil {
		row, err = s.repo.WithContext(ctx).LatestStudioMaterialAuthorityForProduct(owner, s.studioGateway(ctx).Product())
	}
	return s.materialsWithAuthority(ctx, row, err)
}

func (s *Service) materialsWithAuthority(ctx context.Context, row *model.StudioMaterialAuthority, err error) (*platformclient.Materials, error) {
	if err != nil {
		return nil, NewAppError(409, "素材授权需要刷新，请重新打开工作区")
	}
	if row == nil || row.UserID == "" || !strings.HasPrefix(row.AuthorizationEncrypted, encryptedSettingPrefix) {
		return nil, NewAppError(409, "素材授权记录无效，请重新打开工作区")
	}
	grant, err := s.decryptSettingSecret(row.AuthorizationEncrypted)
	if err != nil {
		return nil, err
	}
	return s.studioGateway(ctx).Client.WorkerMaterials(platformclient.MaterialContext{Authorization: grant, ExpectedAccount: row.UserID}), nil
}

type studioResourceReader struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (r *studioResourceReader) Close() error {
	defer r.cancel()
	return r.ReadCloser.Close()
}

var errStudioMaterialPublishing = errors.New("素材原件正在发布")

// The batch itself can return HTTP 200 before an individual original is published.
// Only the explicit retryable result for the requested item is a readiness signal.
func validateStudioOriginalAccess(ref *model.StudioMaterialReference, item platformclient.AccessResult) error {
	if item.ItemID != ref.ResourceID {
		return NewAppError(502, "素材访问响应不匹配")
	}
	if item.Status == "error" && item.Error != nil {
		switch item.Error.Code {
		case "materials_variant_not_ready":
			if item.Error.Retryable {
				return WrapAppError(503, errStudioMaterialPublishing.Error(), errStudioMaterialPublishing)
			}
		case "materials_forbidden":
			return Forbidden("无权读取素材原件，请检查素材授权")
		case "materials_not_found":
			return NotFound("素材原件不存在或不可访问")
		}
		return NewAppError(502, "素材服务未能提供原件")
	}
	if item.Status != "ready" || item.Error != nil || item.AssetID != ref.AssetID || item.VersionID != ref.VersionID || item.FileID != ref.FileID || item.ActualVariant != "original" {
		return NewAppError(502, "素材访问版本不匹配")
	}
	address, err := url.Parse(item.URL)
	if err != nil || address.Scheme != "https" || address.Hostname() == "" || address.User != nil || address.Fragment != "" {
		return NewAppError(502, "素材访问地址无效")
	}
	if expires, err := time.Parse(time.RFC3339, item.ExpiresAt); err != nil || !expires.After(time.Now()) {
		return NewAppError(502, "素材访问凭证无效或已过期")
	}
	return nil
}

func (s *Service) openStudioInternalResource(owner string, resource *model.Resource, rangeHeader string) (*ResourceStream, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	ok := false
	defer func() {
		if !ok {
			cancel()
		}
	}()
	ref, err := s.repo.WithContext(ctx).StudioMaterialReference(owner, resource.ID)
	if err != nil {
		return nil, err
	}
	ctx, err = s.storedProductContext(ctx, ref.Product)
	if err != nil {
		return nil, err
	}
	materials, err := s.studioInternalMaterials(ctx, owner)
	if err != nil {
		return nil, err
	}
	access, err := materials.Access(ctx, platformclient.AccessRequest{Items: []platformclient.AccessItem{{ItemID: resource.ID, AssetID: ref.AssetID, VersionID: ref.VersionID, BindingID: ref.BindingID, Purpose: "download", Variant: "original"}}})
	if err != nil {
		return nil, studioMaterialError(err)
	}
	if len(access.Data.Results) != 1 {
		return nil, NewAppError(502, "素材访问响应不完整")
	}
	item := access.Data.Results[0]
	if err := validateStudioOriginalAccess(ref, item); err != nil {
		return nil, err
	}
	if _, err = ValidateOutboundURL(item.URL); err != nil {
		return nil, NewAppError(502, "素材访问地址无效")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, item.URL, nil)
	if err != nil {
		return nil, NewAppError(502, "素材读取失败")
	}
	if rangeHeader != "" {
		req.Header.Set("Range", rangeHeader)
	}
	response, err := OutboundHTTPClient(3 * time.Minute).Do(req)
	if err != nil {
		return nil, NewAppError(502, "素材读取失败")
	}
	if response.StatusCode != 200 && response.StatusCode != 206 {
		response.Body.Close()
		return nil, NewAppError(502, "素材文件暂时无法读取")
	}
	ok = true
	return &ResourceStream{Resource: resource, Body: &studioResourceReader{ReadCloser: response.Body, cancel: cancel}, StatusCode: response.StatusCode, ContentLength: response.ContentLength, AcceptRanges: response.Header.Get("Accept-Ranges"), ContentRange: response.Header.Get("Content-Range")}, nil
}

func (s *Service) uploadStudioDerivedImage(owner, command string, data []byte, width, height int) (*model.Resource, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	ctx = s.domainContext(ctx, "drama")
	materials, err := s.studioInternalMaterials(ctx, owner)
	if err != nil {
		return nil, err
	}
	id := uuid.NewSHA1(uuid.NameSpaceURL, []byte("studio-derived\n"+owner+"\n"+command)).String()
	input := StudioUploadRequest{CommandID: id, Filename: "tail.png", ContentType: "image/png", ByteLength: strconv.Itoa(len(data)), SHA256: fmt.Sprintf("%x", sha256.Sum256(data)), StudioResourceMeta: StudioResourceMeta{Width: width, Height: height}}
	raw, _ := json.Marshal(input)
	intent, err := s.repo.CreateStudioMaterialUpload(model.StudioMaterialUpload{Product: s.studioGateway(ctx).Product(), ID: id, UserID: owner, CommandID: "studio-derived-" + id, IntentJSON: string(raw)})
	if err != nil {
		return nil, err
	}
	if intent.IntentJSON != string(raw) {
		return nil, NewAppError(409, "原派生文件内容已变化")
	}
	call := studioMaterialCall{s: s, ctx: ctx, userID: owner, m: materials, response: &platformclient.Response{Header: make(http.Header)}}
	var result platformclient.Result[platformclient.UploadSession]
	if intent.UploadID != "" {
		result, err = materials.UploadStatus(ctx, intent.UploadID)
	} else {
		result, err = materials.CreateUpload(ctx, platformclient.UploadCreate{CommandID: intent.CommandID, Filename: input.Filename, ContentType: input.ContentType, ByteLength: input.ByteLength, SHA256: input.SHA256})
	}
	if err != nil {
		return nil, studioMaterialError(err)
	}
	out, err := call.uploadResult(intent, result.Data, true)
	if err != nil {
		return nil, err
	}
	if out.Resource != nil {
		return out.Resource, nil
	}
	if result.Data.State == "awaiting_upload" {
		partSize, err := strconv.ParseInt(result.Data.PartSize, 10, 64)
		if err != nil || partSize <= 0 {
			return nil, NewAppError(502, "派生文件分片信息无效")
		}
		parts := []platformclient.UploadPart{}
		for _, ticket := range result.Data.Tickets {
			expires, expiryErr := time.Parse(time.RFC3339, ticket.ExpiresAt)
			if expiryErr != nil || !expires.After(time.Now()) {
				return nil, NewAppError(409, "派生文件上传票据已过期，请读取原上传状态")
			}
			start := int64(ticket.PartNumber-1) * partSize
			if ticket.PartNumber <= 0 || start < 0 || start >= int64(len(data)) || ticket.Method != http.MethodPut {
				return nil, NewAppError(502, "派生文件上传票据无效")
			}
			u, e := url.Parse(ticket.URL)
			if e != nil || u.Scheme != "https" || u.User != nil {
				return nil, NewAppError(502, "派生文件上传地址无效")
			}
			if _, e = ValidateOutboundURL(ticket.URL); e != nil {
				return nil, NewAppError(502, "派生文件上传地址无效")
			}
			req, e := http.NewRequestWithContext(ctx, http.MethodPut, ticket.URL, bytes.NewReader(data[start:min(start+partSize, int64(len(data)))]))
			if e != nil {
				return nil, NewAppError(502, "派生文件上传失败")
			}
			for k, v := range ticket.Headers {
				req.Header.Set(k, v)
			}
			resp, e := OutboundHTTPClient(30 * time.Second).Do(req)
			if e != nil {
				return nil, NewAppError(502, "派生文件上传失败，可读取原上传状态")
			}
			resp.Body.Close()
			if resp.StatusCode < 200 || resp.StatusCode >= 300 {
				return nil, NewAppError(502, "派生文件上传失败")
			}
			parts = append(parts, platformclient.UploadPart{PartNumber: ticket.PartNumber, ETag: resp.Header.Get("ETag")})
		}
		result, err = materials.CompleteUpload(ctx, result.Data.UploadID, platformclient.UploadComplete{Parts: parts})
		if err != nil {
			return nil, studioMaterialError(err)
		}
	}
	for {
		out, err = call.uploadResult(intent, result.Data, true)
		if err != nil {
			return nil, err
		}
		if out.Resource != nil {
			return out.Resource, nil
		}
		if result.Data.State != "verifying" && result.Data.State != "sealing" {
			return nil, NewAppError(409, "派生文件尚未就绪，请读取原上传状态")
		}
		select {
		case <-ctx.Done():
			return nil, NewAppError(409, "派生文件仍在校验，请重新处理原视频结果")
		case <-time.After(time.Second):
		}
		result, err = materials.UploadStatus(ctx, result.Data.UploadID)
		if err != nil {
			return nil, studioMaterialError(err)
		}
	}
}
