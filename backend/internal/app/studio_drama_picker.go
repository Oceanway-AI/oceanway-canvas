package app

import (
	"encoding/json"
	"net/http"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/platformintegration"
)

// Keep the signed-in user's original delta and form digests intact. Editing
// hints travel once per changed form, including forms shared by several models.
type studioMediaPickerResponse struct {
	platformclient.MediaPickerDelta
	Drama map[string]dramaPickerOption `json:"drama,omitempty"`
}

type dramaPickerOption struct {
	DramaModelOption
	Reason string `json:"reason,omitempty"`
}

// Only the editable subset is needed for the picker. Never cache these forms
// as executable models. Pricing and submission require the published detail.
func studioDramaPickerOption(raw json.RawMessage) (dramaPickerOption, error) {
	var form struct {
		Editor   string `json:"editor"`
		Kind     string `json:"kind"`
		Default  string `json:"default_variant"`
		Variants []struct {
			platformintegration.NativeEndpoint
			Binding struct {
				platformintegration.NativeRequestVariant
				Rules   json.RawMessage `json:"parameter_rules"`
				Choices []struct {
					platformintegration.NativeSupplyAlternative
					Rules json.RawMessage `json:"parameter_rules"`
				} `json:"choices"`
			} `json:"binding"`
		} `json:"variants"`
	}
	invalid := NewAppError(http.StatusBadGateway, "平台模型表单与制作编辑器不匹配，请刷新目录")
	if json.Unmarshal(raw, &form) != nil || form.Editor != "studio-native.v1" || (form.Kind != "image" && form.Kind != "video") {
		return dramaPickerOption{}, invalid
	}
	var media studioDramaMediaModel
	var selected *platformintegration.ModelSelection
	for _, variant := range form.Variants {
		n := variant.Binding.NativeRequestVariant
		n.Schema = variant.Binding.Rules
		if variant.ID == "" || n.ID == "" || n.Protocol == "" || n.Protocol != variant.GatewayProtocol ||
			n.Path == "" || len(n.Modes) == 0 || len(n.Schema) == 0 || n.Schema[0] != '{' {
			return dramaPickerOption{}, invalid
		}
		if choices := variant.Binding.Choices; choices != nil {
			options := make([]platformintegration.NativeSupplyAlternative, len(choices))
			for i, choice := range choices {
				if len(choice.Rules) == 0 || choice.Rules[0] != '{' {
					return dramaPickerOption{}, invalid
				}
				options[i] = choice.NativeSupplyAlternative
				options[i].Schema = choice.Rules
				if options[i].References == nil {
					options[i].References = []platformintegration.NativeReferenceSlot{}
				}
			}
			n.SupplyAlternatives, _ = json.Marshal(options)
			if _, err := n.Alternatives(); err != nil {
				return dramaPickerOption{}, invalid
			}
		}
		v := platformintegration.ModelSelection{Kind: form.Kind, NativeEndpoint: variant.NativeEndpoint, GenerationV1: true}
		v.NativeRequest = &n
		media.Variants = append(media.Variants, v)
		if variant.ID == form.Default {
			selected = &v
		}
	}
	if selected == nil {
		return dramaPickerOption{}, invalid
	}
	config := studioCapabilityProjection(*selected)
	studioProjectReferenceChoices(config[form.Kind].(map[string]any), media.Variants)
	data, err := json.Marshal(config)
	if err != nil || json.Unmarshal(data, &media.Caps) != nil {
		return dramaPickerOption{}, invalid
	}
	media.Defaults = selected.Defaults
	o := dramaPickerOption{DramaModelOption: DramaModelOption{Capability: form.Kind}}
	_, o.Reason = studioDramaOptionMedia(&o.DramaModelOption, media)
	return o, nil
}

func studioDramaOptionMedia(o *DramaModelOption, media studioDramaMediaModel) (dramaVideoProfile, string) {
	if o.Capability == "video" {
		p, err := studioDramaVideoProfile(media, o.Choice.ModelKey)
		if err != nil {
			return dramaVideoProfile{}, err.Error()
		}
		o.VideoDuration = &p.video.Duration
		o.VideoRatios, o.MaxVideoSeconds, o.TailFrameChain = p.ratios(), p.maxSeconds(), p.supportsTailFrame()
		o.VideoResolutions, o.DefaultVideoResolution = dramaVideoResolutionsFor(p.video)
		o.GenerateAudio, o.MinReferenceImages, o.MaxAudios = &p.GenerateAudio, p.MinImages, p.MaxAudios
		return p, ""
	}
	if o.Capability == "image" && media.Caps.Image != nil {
		if spec, err := CapabilitySpecFromModelCapabilityConfig(&media.Caps, "image"); err == nil {
			o.ImageResolutions, o.DefaultImageResolution = dramaImageTiersFor(spec), dramaDefaultImageTier(spec, media.Defaults)
			for _, ratio := range dramaAssetRatios {
				if dramaImageRequestForSpec(spec, media.Defaults, ratio, "").Issue == "" {
					o.ImageRatios = append(o.ImageRatios, ratio)
				}
			}
		}
	}
	return dramaVideoProfile{}, ""
}
