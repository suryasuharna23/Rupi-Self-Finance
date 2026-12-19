// Command fake-telegram serves the fake used by end-to-end tests on kind. It is not
// part of the product.
package main

import (
	"log"
	"net/http"
	"os"
	"time"

	"github.com/suryasuharna23/rupi/internal/fakes"
)

func main() {
	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		addr = ":8081"
	}
	srv := &http.Server{Addr: addr, Handler: fakes.NewTelegram(), ReadHeaderTimeout: 10 * time.Second}
	log.Fatal(srv.ListenAndServe())
}
