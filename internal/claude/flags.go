package claude

import "time"

// These are changed only after the user's hand checks (spec 11.1).

// RaceEntries lists the Claude entry points whose prompts are held in race mode
// whatever the setting says.
var RaceEntries = map[string]bool{}

// AnswerQuestions says whether questions can be answered from the phone.
const AnswerQuestions = true

// InteractiveStop says whether an interactive session can be stopped.
const InteractiveStop = true

// How long a permission prompt is held in each mode.
const RaceHold, HandoffHold = 580 * time.Second, 45 * time.Second
