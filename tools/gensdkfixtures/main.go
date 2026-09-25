// Command gensdkfixtures regenerates the Go SDK-produced claim fixtures for
// the cross-SDK conformance suites (WS9.3). The committed bodies under
// clients/fixtures/sdk-go/ must always be the output of this program — never
// hand-edited:
//
//	go run ./tools/gensdkfixtures -out clients/fixtures/sdk-go
//
// See the journey package for what is captured and how it is normalized.
package main

import (
	"flag"
	"fmt"
	"os"

	"jiv.dev/jiv/tools/gensdkfixtures/journey"
)

func main() {
	out := flag.String("out", "clients/fixtures/sdk-go", "directory to write the fixtures into")
	flag.Parse()
	if err := journey.Capture(*out); err != nil {
		fmt.Fprintf(os.Stderr, "gensdkfixtures: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("wrote %d fixtures to %s\n", len(journey.Files), *out)
}
