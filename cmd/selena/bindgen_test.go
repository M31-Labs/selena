package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const bindgenTestSource = `material First {
    param value : float = 0.5
    surface(geo) -> color { return rgb(value, value, value) }
}
material Second {
    param tint : color = rgb(0.1, 0.2, 0.3)
    surface(geo) -> color { return tint }
}`

func TestBindgenCommandFlagsAndOutput(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "materials.sel")
	if err := os.WriteFile(input, []byte(bindgenTestSource), 0o644); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(dir, "generated.go")
	if err := run([]string{"bindgen", "-pkg", "bindings", "-type", "Chosen", "-material", "First", "-o", output, input}); err != nil {
		t.Fatal(err)
	}
	generated, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(generated), "package bindings") || !strings.Contains(string(generated), "type Chosen struct") || !strings.Contains(string(generated), "Value") || !strings.Contains(string(generated), "float32") {
		t.Fatalf("CLI flags were not applied:\n%s", generated)
	}

	var stdout bytes.Buffer
	if err := bindgenCommand([]string{"-pkg", "stdoutpkg", input}, &stdout); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), "package stdoutpkg") {
		t.Fatalf("default output was not written to stdout:\n%s", stdout.String())
	}
}

func TestBindgenCommandErrorsAndDeterminism(t *testing.T) {
	if err := bindgenCommand(nil, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "usage: selena bindgen") {
		t.Fatalf("missing argument error = %v", err)
	}
	dir := t.TempDir()
	input := filepath.Join(dir, "materials.sel")
	if err := os.WriteFile(input, []byte(bindgenTestSource), 0o644); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := bindgenCommand([]string{"-material", "Unknown", input}, &output); err == nil || !strings.Contains(err.Error(), `unknown material "Unknown"`) {
		t.Fatalf("unknown material error = %v", err)
	}
	first := new(bytes.Buffer)
	second := new(bytes.Buffer)
	if err := bindgenCommand([]string{input}, first); err != nil {
		t.Fatal(err)
	}
	if err := bindgenCommand([]string{input}, second); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first.Bytes(), second.Bytes()) {
		t.Fatal("CLI output is not deterministic")
	}
}
