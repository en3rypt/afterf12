package model

// PrivateView is the private connection as the editor sees it.
type PrivateView struct {
	On      bool   `json:"on"`
	State   string `json:"state"`   // ready | missing | stopped | nohttps | busy | on | broken | working
	Address string `json:"address"` // https://name:47802, or ""
	Command string `json:"command"` // what turning on runs
	Exposed bool   `json:"exposed"` // a Tailscale rule points at the editor
	Message string `json:"message,omitempty"`
	Left    bool   `json:"left"` // off, but the rule we set may still be there
}

// PrivateRequest turns the private connection on or off.
type PrivateRequest struct {
	On bool `json:"on"`
}
