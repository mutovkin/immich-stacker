// Command serve runs the simulated Immich server on the given address, so that a built
// image can be tried without a real one. It prints the API key once it accepts requests.
package main

import (
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/mutovkin/immich-stacker/internal/immichtest"
)

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: serve <address>")
	}
	listener, err := net.Listen("tcp", os.Args[1]) //nolint:noctx // runs until it is stopped
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(immichtest.Key)
	server := &http.Server{Handler: immichtest.New(immichtest.Library()), ReadHeaderTimeout: time.Minute}
	log.Fatal(server.Serve(listener))
}
