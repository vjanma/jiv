// genfixtures writes the golden conformance fixtures (T-03, Article IX).
//
// It is deliberately independent of the jiv implementation: it imports
// nothing from internal/, derives its keys from fixed seeds, and carries its
// own canonical JSON encoder (sorted keys, integers and strings only, which
// is all the fixtures use). Fixtures describe what a conforming
// implementation must accept or reject; they are never copied from
// implementation output.
//
// The fixture corpus is built per spec chapter (tools/genfixtures/chapters/):
// each chapter file contributes its fixtures with their requirements[]
// mappings, and regeneration is the only edit path for a fixture.
//
// Usage: go run ./tools/genfixtures [-out fixtures/conformance]
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"jiv.dev/jiv/tools/genfixtures/chapters"
)

func main() {
	out := flag.String("out", "fixtures/conformance", "output directory")
	flag.Parse()
	if err := os.MkdirAll(*out, 0o755); err != nil {
		panic(err)
	}
	names := map[string]bool{}
	corpus := append(chapters.Design(), chapters.Compare()...)
	corpus = append(corpus, chapters.Why()...)
	corpus = append(corpus, chapters.Interface()...)
	corpus = append(corpus, chapters.Graph()...)
	corpus = append(corpus, chapters.Constitution()...)
	corpus = append(corpus, chapters.Rebase()...)
	for _, f := range corpus {
		if names[f.Name] {
			panic("duplicate fixture name " + f.Name)
		}
		names[f.Name] = true
		b, err := json.MarshalIndent(f, "", "  ")
		if err != nil {
			panic(err)
		}
		rel := f.Name + ".json"
		if f.Dir != "" {
			rel = f.Dir + "/" + f.Name + ".json"
			if err := os.MkdirAll(filepath.Join(*out, f.Dir), 0o755); err != nil {
				panic(err)
			}
		}
		if err := os.WriteFile(filepath.Join(*out, rel), append(b, '\n'), 0o644); err != nil {
			panic(err)
		}
	}
	fmt.Printf("wrote %d fixtures to %s\n", len(names), *out)
}
