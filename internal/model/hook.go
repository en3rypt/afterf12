package model

import "encoding/json"

// HookInput is the payload Claude Code sends to a hook. Unknown fields are
// ignored.
type HookInput struct {
	SessionID        string             `json:"session_id"`
	Cwd              string             `json:"cwd"`
	HookEventName    string             `json:"hook_event_name"`
	PermissionMode   string             `json:"permission_mode,omitempty"`
	ToolName         string             `json:"tool_name,omitempty"`
	ToolInput        json.RawMessage    `json:"tool_input,omitempty"`
	Suggestions      []PermissionUpdate `json:"permission_suggestions,omitempty"`
	AgentID          string             `json:"agent_id,omitempty"`
	AgentType        string             `json:"agent_type,omitempty"`
	Prompt           string             `json:"prompt,omitempty"`
	NotificationType string             `json:"notification_type,omitempty"`
	Message          string             `json:"message,omitempty"`
	Reason           string             `json:"reason,omitempty"`
	Source           string             `json:"source,omitempty"`
	Error            string             `json:"error,omitempty"`
	BackgroundTasks  []json.RawMessage  `json:"background_tasks,omitempty"`
}

// PermissionUpdate is a suggested change to the permission rules.
type PermissionUpdate struct {
	Type        string           `json:"type"`
	Rules       []PermissionRule `json:"rules,omitempty"`
	Behavior    string           `json:"behavior,omitempty"`
	Mode        string           `json:"mode,omitempty"`
	Directories []string         `json:"directories,omitempty"`
	Destination string           `json:"destination,omitempty"`
}

// PermissionRule is one permission rule.
type PermissionRule struct {
	ToolName    string `json:"toolName"`
	RuleContent string `json:"ruleContent,omitempty"`
}
