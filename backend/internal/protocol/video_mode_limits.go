package protocol

type VideoModeLimit struct {
	MaxImages  int      `json:"maxImages"`
	InputRoles []string `json:"inputRoles"`
	Ratios     []string `json:"ratios"`
}
