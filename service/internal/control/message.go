package control

// Request is the JSON payload of a request frame. Headers carries only what
// the API needs (Content-Type etc.); Authorization is injected per request
// by the bridge — the UI never holds a token.
type Request struct {
	ID      uint64            `json:"id"`
	Method  string            `json:"method"`
	Path    string            `json:"path"` // e.g. /api/v1/alerts?severity=high
	Headers map[string]string `json:"headers,omitempty"`
	Body    string            `json:"body,omitempty"`
}

// Response is the JSON payload of a response frame.
type Response struct {
	ID     uint64            `json:"id"`
	Status int               `json:"status"`
	Body   string            `json:"body,omitempty"`
	Header map[string]string `json:"headers,omitempty"`
}
