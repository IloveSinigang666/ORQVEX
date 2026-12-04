package control

import (
	"encoding/json"
	"fmt"
)

// decodeRequest unmarshals a request frame. A malformed frame yields a
// ready-to-write error response (second return value).
func decodeRequest(raw []byte) (*Request, *Response) {
	var req Request
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, errorResponse(0, 400, fmt.Sprintf("malformed request frame: %v", err))
	}
	return &req, nil
}

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		// Frames are plain data; marshal failure is a programming error.
		panic(fmt.Sprintf("control: marshal frame: %v", err))
	}
	return b
}
