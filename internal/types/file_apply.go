package types

type FileApplyResult struct {
	Created       []string `json:"created,omitempty"`
	Modified      []string `json:"modified,omitempty"`
	Renamed       []string `json:"renamed,omitempty"`
	Deleted       []string `json:"deleted,omitempty"`
	Failed        []string `json:"failed,omitempty"`
	AffectedFiles []string `json:"affectedFiles,omitempty"`
	Message       string   `json:"message,omitempty"`
	Summary       string   `json:"summary"`
	Success       bool     `json:"success"`
}
