// jivconf drives an arbitrary jiv binary through the conformance fixture
// corpus and reports requirement coverage. The binary under test is handed
// over by path; the suite owns scaffolding and judgment, the binary owns
// behavior. Exit codes: 0 zero unexpected failures, 1 unexpected failures
// exist, 2 harness error (bad invocation, missing binary, scaffold crash).
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"jiv.dev/jiv/conformance/coverage"
	"jiv.dev/jiv/conformance/driver"
)

func main() {
	bin := flag.String("bin", "", "path to the jiv binary under test")
	fixtures := flag.String("fixtures", "fixtures/conformance", "directory of fixture files")
	reqsPath := flag.String("requirements", "requirements.yaml", "path to requirements.yaml")
	format := flag.String("format", "human", "report format: human|json")
	only := flag.String("only", "", "comma-separated requirement ids to restrict the run to")
	class := flag.String("class", "", "requirement class filter: must|should|may")
	matrix := flag.String("matrix", "", "write the WS10.1 spec-coverage matrix to this path (requires an unfiltered run)")
	flag.Parse()

	if *bin == "" {
		fmt.Fprintln(os.Stderr, "jivconf: --bin is required (path to the jiv binary under test)")
		os.Exit(2)
	}
	if *matrix != "" && (*only != "" || *class != "") {
		fmt.Fprintln(os.Stderr, "jivconf: -matrix requires an unfiltered run (no -only/-class)")
		os.Exit(2)
	}
	switch *format {
	case "human", "json":
	default:
		fmt.Fprintf(os.Stderr, "jivconf: unknown --format %q (human|json)\n", *format)
		os.Exit(2)
	}

	opts := driver.Options{
		Bin:              *bin,
		FixturesDir:      *fixtures,
		RequirementsPath: *reqsPath,
	}
	for _, id := range strings.Split(*only, ",") {
		if id = strings.TrimSpace(id); id != "" {
			opts.Only = append(opts.Only, id)
		}
	}
	if *class != "" {
		// The class filter selects the requirement ids of that class and
		// unions them with --only, so both restrictions apply.
		file, viol := driver.LoadRequirements(*reqsPath)
		if len(viol) > 0 {
			fmt.Fprintf(os.Stderr, "jivconf: requirements.yaml invalid: %v\n", viol)
			os.Exit(2)
		}
		found := 0
		for _, entry := range file.Requirements {
			if entry.Class == *class {
				opts.Only = append(opts.Only, entry.ID)
				found++
			}
		}
		if found == 0 {
			fmt.Fprintf(os.Stderr, "jivconf: no requirements of class %q\n", *class)
			os.Exit(2)
		}
	}

	rep, err := driver.Run(opts)
	if err != nil {
		fmt.Fprintf(os.Stderr, "jivconf: %v\n", err)
		os.Exit(2)
	}
	if *matrix != "" {
		if err := os.WriteFile(*matrix, []byte(coverage.Build(rep).Render()), 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "jivconf: %v\n", err)
			os.Exit(2)
		}
	}
	switch *format {
	case "json":
		b, err := json.MarshalIndent(rep, "", "  ")
		if err != nil {
			fmt.Fprintf(os.Stderr, "jivconf: %v\n", err)
			os.Exit(2)
		}
		fmt.Println(string(b))
	case "human":
		fmt.Print(driver.RenderHuman(rep))
	}
	os.Exit(rep.ExitCode())
}
