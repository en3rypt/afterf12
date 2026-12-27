package model

// UsageWindow is one limit of an agent's plan and how much of it is used.
type UsageWindow struct {
	Agent    string `json:"agent"`    // Source* above
	Kind     string `json:"kind"`     // 5h | day | week | month | spend | other
	Used     int    `json:"used"`     // percent, can exceed 100
	ResetsAt int64  `json:"resetsAt"` // ms
	At       int64  `json:"at"`       // ms, when it was read
}

// UsageStatus says to the editor how Claude's limits are read.
type UsageStatus struct {
	Wrap    string            `json:"wrap"`   // off | on | edited | unusable
	Line    bool              `json:"line"`   // the user has a status line
	Policy  string            `json:"policy"` // as in ClaudeStatus
	Windows List[UsageWindow] `json:"windows"`
}

// UsagePlan is the change that would put our command around the user's status
// line.
type UsagePlan struct {
	ID     string `json:"id"`
	Path   string `json:"path"`
	Before string `json:"before"` // the command only
	After  string `json:"after"`  // the command only
}
