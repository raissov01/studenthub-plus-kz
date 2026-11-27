// Command exam-bundle-check validates exam-bundle/1 files offline with the importer's own rules (strict decode +
// exam.ValidateBundle), so a bundle built by tools/exam-keys is known to import before it is uploaded.
//
//	cd backend && go run ./cmd/exam-bundle-check ~/siva-exam-content/c16/bundles/*.json
//
// Prints one line per file (items, flagged items, problems) and exits 1 when any file has a problem.
package main

import (
	"fmt"
	"os"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/exam"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: exam-bundle-check FILE.json ...")
		os.Exit(2)
	}
	bad := false
	for _, path := range os.Args[1:] {
		raw, err := os.ReadFile(path)
		if err != nil {
			fmt.Printf("%s: %v\n", path, err)
			bad = true
			continue
		}
		b, err := exam.ParseBundle(raw)
		if err != nil {
			fmt.Printf("%s: parse: %v\n", path, err)
			bad = true
			continue
		}
		errs := exam.ValidateBundle(b)
		items, flagged := 0, 0
		for _, s := range b.Sections {
			for _, m := range s.Modules {
				for _, g := range m.Groups {
					for _, it := range g.Items {
						items++
						if len(it.QAFlags) > 0 {
							flagged++
						}
					}
				}
			}
		}
		fmt.Printf("%s: %d items, %d flagged, %d problems\n", path, items, flagged, len(errs))
		for _, e := range errs {
			fmt.Printf("  %s\n", e)
		}
		if len(errs) > 0 {
			bad = true
		}
	}
	if bad {
		os.Exit(1)
	}
}
