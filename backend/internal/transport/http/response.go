package http

import (
	"encoding/json"
	"net/http"
)

func writeError(w http.ResponseWriter, status int, code, message, requestID string) {
	payload := map[string]any{"error": map[string]string{"code": code, "message": message}}
	if requestID != "" {
		payload["request_id"] = requestID
	}
	writeJSON(w, status, payload)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		// The response may already be committed; there is no safe second response.
		return
	}
}
