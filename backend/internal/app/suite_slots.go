package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type SuiteSlotTarget struct {
	Project         SuiteProjectRef `json:"project"`
	SlotID          string          `json:"slotId"`
	EpisodeID       string          `json:"episodeId,omitempty"`
	ShotID          string          `json:"shotId,omitempty"`
	TargetProductID string          `json:"targetProductId,omitempty"`
	TargetSkuID     string          `json:"targetSkuId,omitempty"`
}
type SuiteSlotBaseline struct {
	SourceRevision int64  `json:"sourceRevision"`
	SlotRevision   int64  `json:"slotRevision"`
	FactsDigest    string `json:"factsDigest,omitempty"`
}
type SuiteFixedMedia struct {
	AssetID   string `json:"assetId"`
	VersionID string `json:"versionId"`
	FileID    string `json:"fileId"`
	SHA256    string `json:"sha256"`
}
type suiteSlotCommit struct {
	Environment      string
	UserID           string
	CommandID        string
	CandidateID      string
	CandidateVersion int64
	Target           SuiteSlotTarget
	Baseline         SuiteSlotBaseline
	Media            SuiteFixedMedia
	ResourceID       string
}

func suiteSlotIntentDigest(in suiteSlotCommit) string {
	in.ResourceID = ""
	raw, _ := json.Marshal(in)
	hash := sha256.Sum256(raw)
	return hex.EncodeToString(hash[:])
}

func (s *Service) enableSuiteCommerceProduct(ctx context.Context, user, project string, expected int64) (*model.EcommerceProject, error) {
	if user == "" || project == "" || expected < 1 {
		return nil, BadAuthRequest("商品项目版本无效")
	}
	var out *model.EcommerceProject
	err := s.repo.WithContext(ctx).WithSuiteSlotRows(user, "commerce", project, "", "", func(tx *repository.Repository, rows repository.SuiteSlotRows) error {
		out = rows.Commerce
		if out.TargetProductID != "" {
			return nil
		}
		if out.Revision != expected {
			return NewAppError(409, "项目已变化，请重新读取")
		}
		return tx.SetSuiteCommerceProduct(out, newID())
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = NotFound("商品项目不存在或无权访问")
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Kept private until the source UI command validates the current Platform user,
// accepted candidate and ready material. There is no bare HTTP adoption route.
func (s *Service) commitSuiteSlot(ctx context.Context, in suiteSlotCommit) (*model.SuiteAdoption, bool, error) {
	if !studioMaterialID.MatchString(in.Environment) || !studioMaterialID.MatchString(in.UserID) || !studioMaterialID.MatchString(in.CommandID) || !studioMaterialID.MatchString(in.CandidateID) || in.CandidateVersion < 1 || in.Baseline.SourceRevision < 0 || in.Baseline.SlotRevision < 0 || !studioMaterialID.MatchString(in.Target.Project.ProjectID) || (in.Target.Project.WorkspaceID != "" && !studioMaterialID.MatchString(in.Target.Project.WorkspaceID)) || !studioMaterialID.MatchString(in.Media.AssetID) || !studioMaterialID.MatchString(in.Media.VersionID) || !studioMaterialID.MatchString(in.Media.FileID) || !studioSHA256.MatchString(in.Media.SHA256) {
		return nil, false, BadAuthRequest("采用目标、版本或媒体无效")
	}
	target := in.Target
	switch target.Project.OwnerProduct {
	case "drama":
		if target.SlotID != "still" || !studioMaterialID.MatchString(target.ShotID) || !studioMaterialID.MatchString(target.EpisodeID) || target.TargetProductID != "" || target.TargetSkuID != "" || in.Baseline.FactsDigest != "" {
			return nil, false, BadAuthRequest("镜头静帧目标无效")
		}
	case "commerce":
		if target.SlotID != "main-image" || !studioMaterialID.MatchString(target.TargetProductID) || target.ShotID != "" || target.EpisodeID != "" || target.TargetSkuID != "" && !studioMaterialID.MatchString(target.TargetSkuID) || !studioSHA256.MatchString(in.Baseline.FactsDigest) {
			return nil, false, BadAuthRequest("商品主图目标无效")
		}
	default:
		return nil, false, Forbidden("采用来源产品无效")
	}
	// Local Resource IDs are resolved separately in each source. They are not
	// part of a user's immutable cross-product adoption intent.
	digest := suiteSlotIntentDigest(in)
	var result *model.SuiteAdoption
	replayed := false
	err := s.repo.WithContext(ctx).WithSuiteSlotRows(in.UserID, target.Project.OwnerProduct, target.Project.ProjectID, target.EpisodeID, target.ShotID, func(tx *repository.Repository, rows repository.SuiteSlotRows) error {
		if rows.Commerce != nil && rows.Commerce.TargetProductID != target.TargetProductID {
			return NotFound("目标商品不存在或已变化")
		}
		old, err := tx.SuiteAdoptionCommand(in.Environment, in.UserID, target.Project.ProjectID, in.CommandID)
		if err == nil {
			if old.PayloadDigest != digest {
				return NewAppError(409, "同一采用命令不能更换候选、目标或版本")
			}
			result = old
			replayed = true
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		sourceRevision, slotRevision := int64(0), int64(0)
		if rows.Shot != nil {
			sourceRevision = rows.Episode.Revision
			slotRevision = rows.Shot.StillRevision
		} else {
			sourceRevision = rows.Commerce.Revision
			slotRevision = rows.Commerce.MainImageRevision
			facts, err := suiteCommerceFactsDigest(rows.Commerce.DraftJSON)
			if err != nil {
				return err
			}
			if facts != in.Baseline.FactsDigest {
				return NewAppError(409, "商品资料已变化，请重新比较")
			}
			var draft EcommerceDraft
			if json.Unmarshal([]byte(rows.Commerce.DraftJSON), &draft) != nil {
				return NewAppError(409, "商品资料不可读取")
			}
			if target.TargetSkuID != "" {
				matches := 0
				for _, sku := range draft.Skus {
					if sku.ID == target.TargetSkuID {
						matches++
					}
				}
				if matches != 1 {
					return NewAppError(409, "目标SKU不存在或已变化")
				}
			}
		}
		if sourceRevision != in.Baseline.SourceRevision || slotRevision != in.Baseline.SlotRevision {
			return NewAppError(409, "源内容或当前版本已变化，请重新比较")
		}
		resource, ref, err := tx.SuiteMaterialForUpdate(in.UserID, in.ResourceID)
		if err != nil {
			return err
		}
		if resource.Provider != "platform" || resource.Status != model.ResourceStatusReady || resource.Kind != "image" || !strings.HasPrefix(resource.MimeType, "image/") || ref.OwnerID != in.UserID || ref.BindingID == "" || ref.AssetID != in.Media.AssetID || ref.VersionID != in.Media.VersionID || ref.FileID != in.Media.FileID || ref.SHA256 != in.Media.SHA256 {
			return NewAppError(409, "固定图片引用尚未就绪或身份不匹配")
		}
		targetJSON, _ := json.Marshal(target)
		result = &model.SuiteAdoption{ID: newID(), Environment: in.Environment, Product: target.Project.OwnerProduct, UserID: in.UserID, WorkspaceID: target.Project.WorkspaceID, ProjectID: target.Project.ProjectID, CommandID: in.CommandID, PayloadDigest: digest, CandidateID: in.CandidateID, CandidateVersion: in.CandidateVersion, TargetJSON: string(targetJSON), SourceRevision: sourceRevision, SlotRevision: slotRevision + 1, ResourceID: resource.ID, BindingID: ref.BindingID, AssetID: ref.AssetID, VersionID: ref.VersionID, FileID: ref.FileID, SHA256: ref.SHA256, CreatedAt: time.Now()}
		if rows.Shot != nil {
			err = tx.SetSuiteDramaStill(rows.Shot, result.ID)
		} else {
			result.SourceRevision++
			err = tx.SetSuiteCommerceMainImage(rows.Commerce, result.ID)
		}
		if err != nil {
			return err
		}
		return tx.CreateSuiteAdoption(result)
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = NotFound("源对象或素材不存在或无权访问")
	}
	if errors.Is(err, repository.ErrSuiteSlotConflict) {
		err = NewAppError(409, "当前采用版本已变化")
	}
	if err != nil {
		return nil, false, err
	}
	return result, replayed, nil
}

func suiteCommerceFactsDigest(raw string) (string, error) {
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	var facts map[string]any
	if decoder.Decode(&facts) != nil || facts == nil || decoder.Decode(new(any)) != io.EOF {
		return "", NewAppError(409, "商品资料不可读取")
	}
	canonical, err := json.Marshal(facts)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(canonical)
	return hex.EncodeToString(digest[:]), nil
}
