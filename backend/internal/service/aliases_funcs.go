package service

import "yingce/backend/internal/app"

var (
	ErrPlaybackNotReady                     = app.ErrPlaybackNotReady
	ErrNotBuiltinSkill                      = app.ErrNotBuiltinSkill
	AllowedPrivateUpstreamHost              = app.AllowedPrivateUpstreamHost
	AppearanceAssetMaxBytes                 = app.AppearanceAssetMaxBytes
	ApplyDefaultOutboundHeaders             = app.ApplyDefaultOutboundHeaders
	ApplyOutboundHeaders                    = app.ApplyOutboundHeaders
	BadAuthRequest                          = app.BadAuthRequest
	CapabilitySpecFromModelCapabilityConfig = app.CapabilitySpecFromModelCapabilityConfig
	ChannelAPIURL                           = app.ChannelAPIURL
	ChannelAPIURLForProtocol                = app.ChannelAPIURLForProtocol
	ChannelSlotFailureDetails               = app.ChannelSlotFailureDetails
	CustomRelayHTTPClient                   = app.CustomRelayHTTPClient
	DecodeCapabilitySpec                    = app.DecodeCapabilitySpec
	DecodeModelCapabilityConfig             = app.DecodeModelCapabilityConfig
	DecodeRelayOutboundHeaders              = app.DecodeRelayOutboundHeaders
	DefaultImageCapabilityConfig            = app.DefaultImageCapabilityConfig
	DefaultModelCapabilityConfig            = app.DefaultModelCapabilityConfig
	DefaultModelCapabilityConfigForModel    = app.DefaultModelCapabilityConfigForModel
	EncodeOutboundHeadersJSON               = app.EncodeOutboundHeadersJSON
	EnsureChatCompletionStreamUsageRequest  = app.EnsureChatCompletionStreamUsageRequest
	Forbidden                               = app.Forbidden
	FormatModelError                        = app.FormatModelError
	GetModelErrorCode                       = app.GetModelErrorCode
	InvalidModelSelection                   = app.InvalidModelSelection
	IsModelError                            = app.IsModelError
	IsProjectNotFound                       = app.IsProjectNotFound
	MatchCapability                         = app.MatchCapability
	ModelCapabilityNotSupported             = app.ModelCapabilityNotSupported
	ModelCatalogMismatch                    = app.ModelCatalogMismatch
	ModelRequestIntentFromTaskInput         = app.ModelRequestIntentFromTaskInput
	ModelRouteUnavailable                   = app.ModelRouteUnavailable
	NewStudio                               = app.NewStudio
	NewSites                                = app.NewSites
	ResetStudioDatabase                     = app.ResetStudioDatabase
	NewAppError                             = app.NewAppError
	NewModelError                           = app.NewModelError
	NormalizeCapabilitySpec                 = app.NormalizeCapabilitySpec
	NormalizeModelCapabilityConfig          = app.NormalizeModelCapabilityConfig
	NormalizeModelCapabilityConfigForModel  = app.NormalizeModelCapabilityConfigForModel
	NormalizeOutboundHeaders                = app.NormalizeOutboundHeaders
	NotFound                                = app.NotFound
	OutboundHTTPClient                      = app.OutboundHTTPClient
	OutboundHTTPClientWithProxy             = app.OutboundHTTPClientWithProxy
	ParseOutboundHeadersJSON                = app.ParseOutboundHeadersJSON
	ProviderRequestFailed                   = app.ProviderRequestFailed
	QuotaExceeded                           = app.QuotaExceeded
	RateLimited                             = app.RateLimited
	ReasonForStatus                         = app.ReasonForStatus
	SanitizeAPICallPayload                  = app.SanitizeAPICallPayload
	StreamUsageOptionRejectedResponse       = app.StreamUsageOptionRejectedResponse
	SystemProxyChatCompletionPath           = app.SystemProxyChatCompletionPath
	Unauthorized                            = app.Unauthorized
	ValidateCapabilitySpec                  = app.ValidateCapabilitySpec
	ValidateCustomRelayURL                  = app.ValidateCustomRelayURL
	ValidateProxyURL                        = app.ValidateProxyURL
	ValidateOutboundHost                    = app.ValidateOutboundHost
	ValidateOutboundURL                     = app.ValidateOutboundURL
	WrapAppError                            = app.WrapAppError
)
