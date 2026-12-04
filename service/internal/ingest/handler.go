package ingest

import (
	"encoding/json"
	"net/http"
)

// Handler builds the Phase 0 ingest mux: health for reachability probes and
// a stub for the webhook route that the REAL alert pipeline replaces in
// Phase 1 (same path, so the EDR config written now keeps working).
func Handler(serviceStatus func() any) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/health", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("POST /api/v1/ingest/webhook/{source}", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusNotImplemented, map[string]string{
			"error": "ingest pipeline arrives in phase 1",
		})
	})
	if serviceStatus != nil {
		mux.HandleFunc("GET /api/v1/service/status", func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusOK, serviceStatus())
		})
	}
	return mux
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
