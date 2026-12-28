package cli

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"m31labs.dev/selena/pipeline"
)

// Compiler handles Kuda build and check after Kuda has parsed its own flags.
// Return false for native Kuda sources and projects, including directories
// whose names happen to end in .sel. Only explicitly set flags count.
func Compiler(fs *flag.FlagSet, inputs, guest []string, w io.Writer) (bool, error) {
	if len(inputs) == 0 || (fs.Name() != "build" && fs.Name() != "check") {
		return false, nil
	}
	path := inputs[0]
	base := path
	for _, ext := range []string{".sel", ".elio", ".sel.json"} {
		if strings.HasSuffix(path, ext) {
			base = strings.TrimSuffix(path, ext)
			break
		}
	}
	if path == base {
		return false, nil
	}
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		return false, nil
	}
	if len(inputs) != 1 || len(guest) != 0 {
		return true, fmt.Errorf("expected a single shader input")
	}
	var target, output string
	var invalid error
	fs.Visit(func(f *flag.Flag) {
		switch {
		case fs.Name() == "build" && f.Name == "target":
			target = f.Value.String()
			if target != "shader" && target != "wasm32" {
				invalid = fmt.Errorf("unsupported shader target %q (use shader or wasm32)", target)
			}
		case fs.Name() == "build" && f.Name == "o":
			output = f.Value.String()
			if output == "" {
				invalid = fmt.Errorf("empty shader output path")
			}
		default:
			invalid = fmt.Errorf("--%s is unsupported for shader inputs", f.Name)
		}
	})
	if invalid != nil {
		return true, invalid
	}

	b, err := compilePackage(pipeline.Options{File: path}, true)
	if err != nil {
		return true, err
	}
	if fs.Name() == "check" {
		_, err := fmt.Fprintf(w, "checked %s\n", path)
		return true, err
	}
	// Match Kuda's inference for -o file.wasm when --target was omitted.
	if target == "wasm32" || (target == "" && strings.EqualFold(filepath.Ext(output), ".wasm")) {
		if output == "" {
			output = base + ".wasm"
		}
		exe, err := os.Executable()
		if err != nil {
			return true, err
		}
		if err := buildWASM(b, exe); err != nil {
			return true, err
		}
		wasm := b.Files["selena.wasm"]
		if err := writeWASM(output, wasm); err != nil {
			return true, err
		}
		_, err = fmt.Fprintf(w, "wrote %s (%d bytes)\n", output, len(wasm))
		return true, err
	}
	if output == "" {
		output = base + ".kuda"
	}
	return true, writePackage(b, output, w)
}

// Publish the completed module once, without overwriting another build.
func writeWASM(path string, wasm []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".selena-*.wasm")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(wasm); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Chmod(f.Name(), 0644); err != nil {
		return err
	}
	return os.Link(f.Name(), path)
}
