package app

import (
	"crypto/hmac"
	"encoding/json"
	"errors"
	"math/big"
	"os"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/platformintegration"
)

func (s *Service) StudioNativePaidEnabled() bool {
	return s.StudioNativeDraftsEnabled() && os.Getenv("STUDIO_NATIVE_PAID_GENERATION") == "true"
}

func (s *Service) StudioDramaRunBudgetEnabled() bool {
	return s.StudioNativePaidEnabled() && os.Getenv("STUDIO_DRAMA_RUN_BUDGET_ENABLED") == "true"
}

type NativePriceReceipt struct {
	Points    string `json:"points"`
	ExpiresAt int64  `json:"expiresAt"`
	Binding   string `json:"binding"`
}

func nativeQuoteStale() *AppError {
	err := NewAppError(409, "本次估价已失效或上限不足，请重新核对费用")
	err.Reason = "studio_native_estimate_stale"
	return err
}

func (s *Service) nativePriceBinding(owner string, req CreateTaskRequest, selected platformintegration.ModelSelection, body []byte, points string, expires int64) (string, error) {
	// The user sets the cap after viewing the estimate. Bind all other inputs,
	// including the exact payout quote, project and original command.
	o := *req.Platform
	o.BillingPreference, o.WalletMaxPoints = "", ""
	req.Platform = &o
	scope, err := json.Marshal([]any{"native-paid-estimate-v1", o.ExpectedPriceVersion, points, expires})
	if err != nil {
		return "", err
	}
	return s.studioSelectionBinding(owner, req, selected, body, string(scope), o.ExpectedCapabilityRevision, o.ExpectedConnectionRevision)
}

func (s *Service) verifyNativeMediaQuote(owner string, req CreateTaskRequest, selected platformintegration.ModelSelection, body []byte) error {
	o := req.Platform
	if o == nil || !o.NativePaidConfirmed {
		return nil
	}
	q := o.NativePriceReceipt
	if q == nil || q.ExpiresAt <= time.Now().Unix() || !studioValidDecimal(q.Points) || !studioValidDecimal(o.WalletMaxPoints) {
		return nativeQuoteStale()
	}
	estimate, _ := new(big.Rat).SetString(q.Points)
	cap, _ := new(big.Rat).SetString(o.WalletMaxPoints)
	if cap.Cmp(estimate) < 0 {
		return nativeQuoteStale()
	}
	binding, err := s.nativePriceBinding(owner, req, selected, body, q.Points, q.ExpiresAt)
	if err != nil {
		return err
	}
	if !hmac.Equal([]byte(binding), []byte(q.Binding)) {
		return nativeQuoteStale()
	}
	return nil
}

// Native workspaces submit one confirmed command using the normal Platform worker,
// never a legacy provider job or an unbounded workflow budget.
func (s *Service) nativePaidAdmission(owner string, req CreateTaskRequest, submit bool) error {
	meta, _ := req.Input["metadata"].(map[string]any)
	source, _ := meta["source"].(string)
	commerceText := source == "ecommerce-agent" && req.Type == "canvas_text"
	if commerceText {
		stage := stringValue(meta["stage"])
		if req.ProjectID != stringValue(meta["ecommerceProjectId"]) || (stage != "creative-directions" && stage != "product-understanding" && stage != "planning") {
			return BadAuthRequest("无效的电商项目或策划阶段")
		}
		source = "studio-native-commerce"
	}
	if source != "studio-native-drama" && source != "studio-native-commerce" {
		if req.Platform != nil && (req.Platform.NativePaidConfirmed || req.Platform.NativePriceReceipt != nil) {
			return BadAuthRequest("工作台生成请求缺少项目来源")
		}
		if req.ProjectID != "" {
			native, err := s.repo.IsNativeWorkspaceProject(req.ProjectID)
			if err != nil {
				return err
			}
			if native {
				return BadAuthRequest("请从工作台确认本次项目生成")
			}
		}
		return nil
	}
	if !s.StudioNativePaidEnabled() {
		return Forbidden("工作台收费生成未开放")
	}
	if req.Platform == nil || owner == "" || req.Platform.ExpectedUserID != owner || req.Platform.WorkspaceID != "" {
		return studioPreviewAccountChanged()
	}
	if !studioMaterialID.MatchString(req.ProjectID) {
		return BadAuthRequest("请先保存项目")
	}
	if source == "studio-native-drama" {
		if _, _, err := s.dramaForUser(owner, req.ProjectID); err != nil {
			return err
		}
		if _, err := s.repo.StudioExecution(owner, req.ProjectID); err == nil {
			failure := NewAppError(409, "此作品已使用整剧预算，请从原短剧制作操作提交")
			failure.Reason = "drama_budget_scope_required"
			return failure
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
	} else {
		if _, err := s.repo.EcommerceProject(owner, req.ProjectID); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return NotFound("电商项目不存在")
			}
			return err
		}
	}
	if req.Type != "canvas_text" && req.Type != "canvas_image" && req.Type != "canvas_video" {
		return BadAuthRequest("请选择文本、图片或视频生成")
	}
	if !submit {
		return nil
	}
	if !req.Platform.NativePaidConfirmed || req.Platform.ExpectedPriceVersion == "" {
		return BadAuthRequest("请明确确认本次收费生成")
	}
	if req.Type != "canvas_text" && (req.Platform.VariantID == "" || req.Platform.ExpectedPriceVersion == "" || !studioValidDecimal(req.Platform.WalletMaxPoints)) {
		return BadAuthRequest("请先获取当前模型估价并确认积分上限")
	}
	return nil
}
