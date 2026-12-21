package main

import (
	"flag"
	"fmt"
	"io"
	"os"

	"m31labs.dev/selena/bindgen"
)

func bindgenCommand(args []string, stdout io.Writer) error {
	flags := flag.NewFlagSet("bindgen", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	packageName := flags.String("pkg", "material", "generated Go package name")
	typeName := flags.String("type", "", "generated Go struct name")
	materialName := flags.String("material", "", "material to bind (defaults to the last material)")
	outPath := flags.String("o", "", "output Go file (defaults to stdout)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 1 {
		return fmt.Errorf("usage: selena bindgen [-pkg name] [-type Name] [-material Mat] [-o out.go] <file.sel>")
	}
	source, err := os.ReadFile(flags.Arg(0))
	if err != nil {
		return fmt.Errorf("read %s: %w", flags.Arg(0), err)
	}
	generated, err := bindgen.Generate(source, bindgen.Options{
		PackageName:  *packageName,
		TypeName:     *typeName,
		MaterialName: *materialName,
	})
	if err != nil {
		return err
	}
	if *outPath != "" {
		if err := os.WriteFile(*outPath, generated.Code, 0o644); err != nil {
			return fmt.Errorf("write %s: %w", *outPath, err)
		}
		return nil
	}
	if _, err := stdout.Write(generated.Code); err != nil {
		return fmt.Errorf("write generated source: %w", err)
	}
	return nil
}
