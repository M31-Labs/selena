// Command selena-compute-grammar regenerates the embedded parser blob used by parse.
package main

import (
	"fmt"
	"os"

	"github.com/odvcencio/gotreesitter/grammargen"
	"m31labs.dev/selena/compute/grammar"
)

func main() {
	_, blob, err := grammargen.GenerateLanguageAndBlob(grammar.ElioGrammar())
	if err != nil {
		fmt.Fprintln(os.Stderr, "selena-compute-grammar: generate parse table:", err)
		os.Exit(1)
	}
	if err := os.WriteFile("grammar.bin", blob, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "selena-compute-grammar: write grammar.bin:", err)
		os.Exit(1)
	}
	fmt.Printf("regenerated grammar.bin (%d bytes)\n", len(blob))
}
