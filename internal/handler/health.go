package handler

import (
	"io"
	"net/http"
)

// health reports that the API process is running. It does not check the
// database.
func health(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	io.WriteString(w, `{"status":"ok"}`)
}
