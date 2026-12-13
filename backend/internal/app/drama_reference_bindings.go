package app

import (
	"fmt"
	"strings"
	"yingce/backend/internal/production"
)

const dramaReferenceBindingsKey = "dramaReferenceBindings"
const dramaAttachmentHeaderKey = "dramaAttachmentHeader"

type dramaReferenceBinding struct {
	Label   string `json:"label"`
	MediaID string `json:"mediaId"`
}

func dramaPromptReferenceLabels(prompt string) []string {
	return production.UnknownReferenceTokens(production.RewriteReferenceTokens(prompt, nil), 0)
}

func dramaReferenceMediaID(reference DramaSegmentReference) string {
	if reference.CastID != "" {
		return "cast:" + reference.CastID
	}
	return "resource:" + reference.ResourceID
}

func dramaReferenceBindings(references []DramaSegmentReference) []dramaReferenceBinding {
	bindings := []dramaReferenceBinding{}
	for _, reference := range references {
		if reference.Sent {
			bindings = append(bindings, dramaReferenceBinding{Label: reference.Label, MediaID: dramaReferenceMediaID(reference)})
		}
	}
	return bindings
}

func dramaAttachmentNumberingError(provider string, labels []string) error {
	return fmt.Errorf("提示词引用了 %s，视频协议 %s 未声明参考图编号规则", strings.Join(labels, "、"), provider)
}
