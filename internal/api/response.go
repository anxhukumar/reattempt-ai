package api

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
)

type errorResponse struct {
	Error string `json:"error"`
}

// DecodeJson decodes a bounded JSON request body into dst.
func DecodeJson(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20) // 1 MB limit
	defer r.Body.Close()

	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		return err
	}
	// Reject trailing garbage after the JSON object.
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return io.ErrUnexpectedEOF
	}
	return nil
}

// RespondWithJSON marshals payload and writes an HTTP JSON response.
func RespondWithJSON(w http.ResponseWriter, code int, payload any) error {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	return json.NewEncoder(w).Encode(payload)
}

// RespondWithWarn logs a client-side 4xx warning and returns msgToClient.
func RespondWithWarn(
	w http.ResponseWriter,
	logger *slog.Logger,
	msgToDev string,
	msgToClient string,
	err error,
	code int,
) {
	logger.Warn(msgToDev, "err", err, "status", code)
	_ = RespondWithJSON(w, code, errorResponse{Error: msgToClient})
}

// RespondWithError logs an internal 5xx error without leaking internal details to the caller.
func RespondWithError(
	w http.ResponseWriter,
	logger *slog.Logger,
	msgToDev string,
	err error,
	code int,
) {
	logger.Error(msgToDev, "err", err, "status", code)
	_ = RespondWithJSON(w, code, errorResponse{Error: "internal server error"})
}
