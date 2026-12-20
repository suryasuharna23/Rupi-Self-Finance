// Package handler is the Vercel function: every /api/* request reaches it (see
// the rewrite in vercel.json) and the Rupi web app answers.
package handler

import (
	"net/http"

	"github.com/suryasuharna23/rupi/internal/serverless"
)

// Handler is the function Vercel calls.
func Handler(w http.ResponseWriter, r *http.Request) {
	serverless.Default.ServeHTTP(w, r)
}
