package cli

import (
	"bytes"
	"flag"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func compilerFlags(t *testing.T, cmd string, args ...string) *flag.FlagSet {
	t.Helper()
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.String("target", "bin", "")
	fs.String("o", "", "")
	fs.Bool("locked", false, "")
	if err := fs.Parse(args); err != nil {
		t.Fatal(err)
	}
	return fs
}

func TestCompilerBuildAndCheck(t *testing.T) {
	const kernel = "@workgroup(8) kernel advance(id: global_invocation_id) { let i = id.x; }"
	for name, source := range map[string]string{"app.elio": kernel, "app.sel": "compute { " + kernel + " }"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			in := filepath.Join(dir, name)
			if err := os.WriteFile(in, []byte(source), 0644); err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			handled, err := Compiler(compilerFlags(t, "check"), []string{in}, nil, &out)
			if !handled || err != nil || !strings.Contains(out.String(), in) {
				t.Fatalf("check: handled=%t output=%s err=%v", handled, out.String(), err)
			}
			if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
				t.Fatalf("check should not create files: %v, %v", files, err)
			}
			build := compilerFlags(t, "build")
			if handled, err := Compiler(build, []string{in}, nil, &out); !handled || err != nil {
				t.Fatalf("build: handled=%t err=%v", handled, err)
			}
			code, err := os.ReadFile(filepath.Join(dir, "app.kuda", "pipeline.kd"))
			if err != nil || !bytes.Contains(code, []byte("import std.selena")) {
				t.Fatalf("missing stdlib import: %s, %v", code, err)
			}
			if _, err := Compiler(build, []string{in}, nil, &out); err == nil {
				t.Fatal("build overwrote an existing package")
			}
			if err := os.WriteFile(in, []byte("missing kernel"), 0644); err != nil {
				t.Fatal(err)
			}
			if _, err := Compiler(compilerFlags(t, "check"), []string{in}, nil, &out); err == nil || !strings.Contains(err.Error(), in) {
				t.Fatalf("check should report a diagnostic with path: %v", err)
			}
		})
	}
}

func TestCompilerDispatch(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "project.sel")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for _, in := range []string{"main.kd", "main.kdm", "kuda.toml", dir, "other.json"} {
		fs := compilerFlags(t, "build", "-o", "output.sel", "--locked")
		if handled, err := Compiler(fs, []string{in}, nil, io.Discard); handled || err != nil {
			t.Fatalf("hijacked Kuda build of %q: %v", in, err)
		}
	}
	for _, tc := range []struct {
		flags     *flag.FlagSet
		in, guest []string
		want      string
	}{
		{compilerFlags(t, "build", "-target=bin"), []string{"test.sel"}, nil, "unsupported"},
		{compilerFlags(t, "check", "--locked"), []string{"test.elio"}, nil, "unsupported"},
		{compilerFlags(t, "build", "-o="), []string{"test.sel.json"}, nil, "empty"},
		{compilerFlags(t, "build"), []string{"test.sel", "test.kd"}, nil, "single"},
		{compilerFlags(t, "check"), []string{"test.sel"}, []string{"arg"}, "single"},
	} {
		if handled, err := Compiler(tc.flags, tc.in, tc.guest, io.Discard); !handled || err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("expected %s, got handled=%t err=%v", tc.want, handled, err)
		}
	}
}

func TestWriteWASMExclusive(t *testing.T) {
	out := filepath.Join(t.TempDir(), "out.wasm")
	if err := writeWASM(out, []byte("first")); err != nil {
		t.Fatal(err)
	}
	if err := writeWASM(out, []byte("second")); !os.IsExist(err) {
		t.Fatalf("expected file exists, got %v", err)
	}
	if b, err := os.ReadFile(out); err != nil || string(b) != "first" {
		t.Fatalf("existing output changed: %s, %v", b, err)
	}
}
