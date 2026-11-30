package app

import "github.com/Oceanway-AI/oceanway-platform/platformclient"

// A policy supplements image stages, never the model's token budget. An
// explicit legacy image closure remains authoritative even with a policy.
func studioImageReferences(policy *platformclient.AgentImagePolicy, capability *platformclient.TextCapability) (TextReferenceConfig, error) {
	if policy != nil && !policy.AllowsInspection(1, 0) {
		return TextReferenceConfig{}, BadAuthRequest("平台图片输入限额无效，请重新读取模型详情")
	}
	if capability != nil {
		if capability.MaxImages <= 0 || capability.MaxImageBytes <= 0 {
			return TextReferenceConfig{}, BadAuthRequest("当前平台模型未开放图片输入")
		}
		refs := TextReferenceConfig{MaxImages: capability.MaxImages, MaxImageBytes: capability.MaxImageBytes}
		if policy != nil {
			refs.MaxImages = min(refs.MaxImages, policy.MaxImagesPerInspection)
		}
		return refs, nil
	}
	if policy == nil {
		return TextReferenceConfig{}, BadAuthRequest("当前模型支持图片输入，平台尚未配置输入限额")
	}
	return TextReferenceConfig{MaxImages: policy.MaxImagesPerInspection, MaxImageBytes: policy.MaxSourceImageBytes}, nil
}

func studioImageInspectionBudget(policy *platformclient.AgentImagePolicy, count, observations int) error {
	if policy != nil && !policy.AllowsInspection(count, observations) {
		return BadAuthRequest("本次看图数量或本轮观察次数超过平台限额")
	}
	return nil
}

func studioImageSourceLimit(policy *platformclient.AgentImagePolicy, originalBytes int64) error {
	if originalBytes <= 0 || originalBytes > textModelImageCompressionMaxInput || policy != nil && !policy.AllowsSourceImage(originalBytes) {
		return BadAuthRequest("图片原件超过平台可处理大小或大小信息无效")
	}
	return nil
}

func studioImageRequestLimit(policy *platformclient.AgentImagePolicy, encodedBytes, requestBytes int64) error {
	if encodedBytes < 0 || encodedBytes > 32<<20 || requestBytes <= 0 || requestBytes > 32<<20 || policy != nil && !policy.AllowsImageRequest(encodedBytes, requestBytes) {
		return BadAuthRequest("图片编码内容或模型请求超过平台大小限制")
	}
	return nil
}
