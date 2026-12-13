package app

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
)

func suiteDigest(raw []byte) string { sum := sha256.Sum256(raw); return hex.EncodeToString(sum[:]) }

func suiteSelectedSlot(snapshot *SuiteProjectSnapshot, target *SuiteSlotTarget) (*SuiteSlotView, error) {
	if target == nil {
		return nil, nil
	}
	if target.Project != snapshot.Ref {
		return nil, Forbidden("目标不属于当前项目")
	}
	for _, slot := range snapshot.Slots {
		base := *target
		base.TargetSkuID = ""
		if base != slot.Target {
			continue
		}
		if target.TargetSkuID != "" && !slices.Contains(slot.SkuIDs, target.TargetSkuID) {
			return nil, NewAppError(409, "目标SKU已变化")
		}
		return &slot, nil
	}
	err := NotFound("目标槽不存在或已变化")
	err.Reason = "suite_target_unavailable"
	return nil, err
}
