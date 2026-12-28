package main

import (
	"flag"
	"fmt"
	"io"
	"os"

	"m31labs.dev/selena/bindgen"
	"m31labs.dev/selena/pipeline"
)

func bindgenCommand(args []string, stdout io.Writer) error {
	flags := flag.NewFlagSet("bindgen", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	lang := flags.String("lang", "go", "binding language (go or kuda)")
	packageName := flags.String("pkg", "material", "generated package name")
	typeName := flags.String("type", "", "generated struct name")
	materialName := flags.String("material", "", "material to bind (defaults to the last material)")
	outPath := flags.String("o", "", "output file (defaults to stdout)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 1 {
		return fmt.Errorf("usage: selena bindgen [-lang go|kuda] [-pkg name] [-type Name] [-material Mat] [-o output] <file.sel>")
	}
	generate := bindgen.Generate
	switch *lang {
	case "go":
	case "kuda":
		generate = bindgen.GenerateKuda
	default:
		return fmt.Errorf("unknown binding language %q (want go or kuda)", *lang)
	}
	source, err := os.ReadFile(flags.Arg(0))
	if err != nil {
		return fmt.Errorf("read %s: %w", flags.Arg(0), err)
	}
	material, kernels, err := pipeline.Split(source)
	if err != nil {
		return fmt.Errorf("%s: %w", flags.Arg(0), err)
	}
	if kernels != nil {
		if _, err := pipeline.ParseCompute(kernels); err != nil {
			return attachSource(flags.Arg(0), source, err)
		}
		if material == nil {
			return fmt.Errorf("%s: bindgen requires a material", flags.Arg(0))
		}
	}
	generated, err := generate(material, bindgen.Options{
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
