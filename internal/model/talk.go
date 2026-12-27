package model

// TalkView is what a phone gets of the conversation of a session.
type TalkView struct {
	Kept    bool            `json:"kept"`  // false: the switch is off
	Since   int64           `json:"since"` // when keeping began
	Entries List[TalkEntry] `json:"entries"`
}

// TalkEntry is one entry of a conversation.
type TalkEntry struct {
	N    int64  `json:"n"`    // grows; starts at the program's start in ms, so never repeats
	Kind string `json:"kind"` // prompt | answer | tool | error | stop
	Word string `json:"word,omitempty"`
	Text string `json:"text"`
	OK   bool   `json:"ok"`
	Cut  bool   `json:"cut,omitempty"`
	At   int64  `json:"at"`
}
