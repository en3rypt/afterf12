package model

// A template is one text file with some pages and what their keys need. These
// are the types of its export and import, section 72.

// TemplateExport says what goes into a template.
type TemplateExport struct {
	Profile string       `json:"profile"`
	Pages   List[string] `json:"pages"`
	Name    string       `json:"name"` // 1 to 40 characters
	Note    string       `json:"note"` // up to 300
}

// TemplateFile is a template as the text of its file, with what to look at
// before passing it on.
type TemplateFile struct {
	Text    string             `json:"text"`
	Notes   List[TemplateNote] `json:"notes"`
	LeftOut List[string]       `json:"leftOut"` // sentences
}

// TemplateNote names a line of a template and what it holds.
type TemplateNote struct {
	Line int    `json:"line"`
	What string `json:"what"`
}

// TemplateParts is what a template holds, ready for the editor to add.
type TemplateParts struct {
	Name     string            `json:"name"`
	Note     string            `json:"note"`
	Pages    List[Page]        `json:"pages"` // new IDs, switched off where needed
	Macros   List[Macro]       `json:"macros"`
	Prompts  List[Prompt]      `json:"prompts"`
	Projects List[Hole]        `json:"projects"` // the places of the user's projects
	Apps     map[string]string `json:"apps"`
	LeftOut  List[string]      `json:"leftOut"` // sentences
}

// Hole is the place of a project in a template. The template has neither its
// name nor its folder: the user chooses which of their projects goes there.
type Hole struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Needed bool   `json:"needed"` // a macro or command needs a project here
}
