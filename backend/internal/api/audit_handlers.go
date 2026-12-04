package api

import (
	"net/http"
	"time"
)

func (s *Server) handleListAudit(w http.ResponseWriter, r *http.Request) {
	qp := r.URL.Query()
	entries, total, err := s.audit.List(r.Context(),
		qp.Get("action"), qp.Get("actor"),
		atoiDefault(qp.Get("limit"), 50), atoiDefault(qp.Get("offset"), 0))
	if err != nil {
		s.log.Error("list audit", "err", err)
		errorJSON(w, http.StatusInternalServerError, "query failed")
		return
	}
	type row struct {
		ID        string    `json:"id"`
		TS        time.Time `json:"ts"`
		Actor     string    `json:"actor"`
		Action    string    `json:"action"`
		Target    string    `json:"target"`
		IP        string    `json:"ip"`
		PrevHash  string    `json:"prevHash"`
		RowHash   string    `json:"rowHash"`
	}
	items := make([]row, 0, len(entries))
	for _, e := range entries {
		items = append(items, row{
			ID: e.ID.String(), TS: e.TS, Actor: e.ActorName, Action: e.Action,
			Target: e.Target, IP: e.IP, PrevHash: e.PrevHash, RowHash: e.RowHash,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

func (s *Server) handleVerifyAudit(w http.ResponseWriter, r *http.Request) {
	res, err := s.audit.Verify(r.Context())
	if err != nil {
		s.log.Error("verify audit", "err", err)
		errorJSON(w, http.StatusInternalServerError, "verify failed")
		return
	}
	writeJSON(w, http.StatusOK, res)
}
