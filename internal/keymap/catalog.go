package keymap

// ArgSpec is the minimal shape of a command argument. It is intentionally a
// small description rather than a full JSON Schema so the command palette can
// render prompts without a schema library.
type ArgSpec struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	Required    bool   `json:"required,omitempty"`
	Description string `json:"description,omitempty"`
}

// Command is one entry in the command-palette catalog. ID is the stable
// identifier used by bindings; Title is what the UI shows.
type Command struct {
	ID          string    `json:"id"`
	Title       string    `json:"title"`
	Category    string    `json:"category"`
	Description string    `json:"description,omitempty"`
	Args        []ArgSpec `json:"args,omitempty"`
}

var catalog = []Command{
	{
		ID:          "palette.open",
		Title:       "Open command palette",
		Category:    "palette",
		Description: "Show the command palette and search every action.",
	},
	{
		ID:          "session.new",
		Title:       "New session",
		Category:    "session",
		Description: "Start a new session in the current workspace.",
	},
	{
		ID:          "prompt.submit",
		Title:       "Send prompt",
		Category:    "run",
		Description: "Submit the current prompt to the active session.",
	},
	{
		ID:          "run.stop",
		Title:       "Stop run",
		Category:    "run",
		Description: "Cancel the active run.",
	},
	{
		ID:          "search.file",
		Title:       "Find file",
		Category:    "search",
		Description: "Open file search for the current workspace.",
	},
	{
		ID:          "search.session",
		Title:       "Search sessions",
		Category:    "search",
		Description: "Search messages across sessions.",
		Args: []ArgSpec{
			{Name: "query", Type: "string", Description: "Search text"},
		},
	},
	{
		ID:          "settings.open",
		Title:       "Open settings",
		Category:    "settings",
		Description: "Open the settings surface.",
	},
	{
		ID:          "diagnostics.open",
		Title:       "Show diagnostics",
		Category:    "diagnostics",
		Description: "Open language-server diagnostics for the workspace.",
	},
	{
		ID:          "session.share",
		Title:       "Share session",
		Category:    "session",
		Description: "Create a shareable export of the active session.",
		Args: []ArgSpec{
			{Name: "format", Type: "string", Description: "Export format (markdown or json)"},
		},
	},
	{
		ID:          "session.compact",
		Title:       "Compact session",
		Category:    "session",
		Description: "Compact the active session transcript.",
		Args: []ArgSpec{
			{Name: "keep", Type: "integer", Description: "Number of recent messages to keep"},
		},
	},
}

// Catalog returns a copy of the command catalog in display order.
func Catalog() []Command {
	out := make([]Command, len(catalog))
	for i, c := range catalog {
		out[i] = c
		if c.Args != nil {
			out[i].Args = append([]ArgSpec(nil), c.Args...)
		}
	}
	return out
}

// CommandByID looks up a catalog entry.
func CommandByID(id string) (Command, bool) {
	for _, c := range catalog {
		if c.ID == id {
			return c, true
		}
	}
	return Command{}, false
}
