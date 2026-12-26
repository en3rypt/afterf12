package claude

import (
	"bytes"
	"encoding/json"

	"deck/internal/model"
)

// The exact replies Claude Code understands (spec 3.9).

const stopReason = "Stopped from phone"

type permissionReply struct {
	HookSpecificOutput permissionOutput `json:"hookSpecificOutput"`
}

type permissionOutput struct {
	HookEventName string   `json:"hookEventName"`
	Decision      decision `json:"decision"`
}

type decision struct {
	Behavior           string                   `json:"behavior"`
	Message            string                   `json:"message,omitempty"`
	Interrupt          *bool                    `json:"interrupt,omitempty"`
	UpdatedPermissions []model.PermissionUpdate `json:"updatedPermissions,omitempty"`
	UpdatedInput       json.RawMessage          `json:"updatedInput,omitempty"`
}

type answeredInput struct {
	Questions json.RawMessage   `json:"questions"`
	Answers   map[string]string `json:"answers"`
}

type stopReply struct {
	Continue           bool           `json:"continue"`
	StopReason         string         `json:"stopReason"`
	HookSpecificOutput *preToolOutput `json:"hookSpecificOutput,omitempty"`
}

type preToolOutput struct {
	HookEventName            string `json:"hookEventName"`
	PermissionDecision       string `json:"permissionDecision"`
	PermissionDecisionReason string `json:"permissionDecisionReason"`
}

// encode returns v as one line of JSON, with <, > and & left as they are.
func encode(v any) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if enc.Encode(v) != nil {
		return nil
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
}

func decisionReply(d decision) []byte {
	return encode(permissionReply{permissionOutput{HookEventName: evPermissionRequest, Decision: d}})
}

func allowReply(rules []model.PermissionUpdate, input json.RawMessage) []byte {
	return decisionReply(decision{Behavior: "allow", UpdatedPermissions: rules, UpdatedInput: input})
}

func denyReply(message string, interrupt bool) []byte {
	return decisionReply(decision{Behavior: "deny", Message: message, Interrupt: &interrupt})
}

// answerReply sends the questions back as they came, with the answers.
func answerReply(input json.RawMessage, answers map[string]string) []byte {
	var in struct {
		Questions json.RawMessage `json:"questions"`
	}
	if json.Unmarshal(input, &in) != nil {
		return nil
	}
	return allowReply(nil, encode(answeredInput{Questions: in.Questions, Answers: answers}))
}

func stopBeforeReply() []byte {
	return encode(stopReply{StopReason: stopReason, HookSpecificOutput: &preToolOutput{
		HookEventName:            evPreToolUse,
		PermissionDecision:       "deny",
		PermissionDecisionReason: stopReason,
	}})
}

func stopAfterReply() []byte {
	return encode(stopReply{StopReason: stopReason})
}
