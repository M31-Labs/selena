package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBindgenKudaCLI(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "materials.sel")
	if err := os.WriteFile(input, []byte(bindgenTestSource), 0644); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := bindgenCommand([]string{"-lang", "kuda", "-material", "First", "-pkg", "paint", "-type", "TestPaint", input}, &out); err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"pkg paint", "struct TestPaint", "Value: f32", "func PackTestPaint("} {
		if !strings.Contains(out.String(), part) {
			t.Fatalf("missing %q in %s", part, out.String())
		}
	}
	out.Reset()
	if err := bindgenCommand([]string{"-lang", "unknown", input}, &out); err == nil || out.Len() != 0 {
		t.Fatal("unrecognized language wrote output or succeeded")
	}
	var def, goOut bytes.Buffer
	if err := bindgenCommand([]string{input}, &def); err != nil {
		t.Fatal(err)
	}
	if err := bindgenCommand([]string{"-lang", "go", input}, &goOut); err != nil || !bytes.Equal(def.Bytes(), goOut.Bytes()) {
		t.Fatalf("explicit Go mode differs from default: %v", err)
	}
}

func TestBindgenComputeBlocks(t *testing.T) {
	const kernel = "compute { @workgroup(16) kernel step(i: global_invocation_id) { let x = i.x; } }\n"
	path := filepath.Join(t.TempDir(), "mixed.sel")
	run := func(source, lang string) (string, error) {
		t.Helper()
		if err := os.WriteFile(path, []byte(source), 0644); err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		err := bindgenCommand([]string{"-lang", lang, path}, &buf)
		return buf.String(), err
	}
	for _, lang := range []string{"kuda", "go"} {
		want, err := run(bindgenTestSource, lang)
		if err != nil {
			t.Fatal(err)
		}
		got, err := run(kernel+bindgenTestSource, lang)
		if err != nil || got != want {
			t.Fatalf("%s: mixed material bindings differ, err=%v", lang, err)
		}
		for _, src := range []string{kernel, "compute {}", strings.Replace(kernel, "i.x", "missing", 1) + bindgenTestSource} {
			if out, err := run(src, lang); err == nil || out != "" {
				t.Errorf("%s: expected failure for %q, got %q, %v", lang, src, out, err)
			}
		}
	}
}
