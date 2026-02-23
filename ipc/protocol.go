package ipc

const ProtocolVersion = 1

const (
	CommandPing    = "ping"
	CommandStatus  = "status"
	CommandRefresh = "refresh"
	CommandFocus   = "focus"
	CommandSetRoot = "set-root"
)

type Request struct {
	V         int    `json:"v"`
	ID        string `json:"id,omitempty"`
	Command   string `json:"cmd"`
	Path      string `json:"path,omitempty"`
	FocusPath string `json:"focus_path,omitempty"`
}

type Response struct {
	V       int    `json:"v"`
	ID      string `json:"id,omitempty"`
	OK      bool   `json:"ok"`
	Error   string `json:"error,omitempty"`
	Session string `json:"session,omitempty"`
	Root    string `json:"root,omitempty"`
	Focused string `json:"focused,omitempty"`
	Message string `json:"message,omitempty"`
}
