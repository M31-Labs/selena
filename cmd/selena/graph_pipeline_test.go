package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGraphPipeline(t *testing.T) {
	const block = "compute {\n" + computeFixture + "\n}\n"
	for _, tc := range []struct{ name, file, src, material string }{
		{"standalone", "double.elio", computeFixture, ""},
		{"compute", "double.sel", block, ""},
		{"mixed", "wet.sel", block + surfaceV1Source, "Wet"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), tc.file)
			if err := os.WriteFile(file, []byte(tc.src), 0o644); err != nil {
				t.Fatal(err)
			}
			output := func(args ...string) string {
				t.Helper()
				return captureStdout(t, func() {
					if err := run(args); err != nil {
						t.Fatalf("%v: %v", args, err)
					}
				})
			}
			raw := output("graph", file)
			var graph graphReport
			if err := json.Unmarshal([]byte(raw), &graph); err != nil {
				t.Fatal(err)
			}
			c := graph.Compute
			if graph.Material != tc.material || graph.SourcePath != file || graph.Counts.Kernels != 1 ||
				c == nil || len(c.Kernels) != 1 || c.Kernels[0].Name != "double_value" ||
				c.Kernels[0].WorkgroupSize != [3]int{8, 1, 1} || len(c.Bindings) != 2 || c.Bindings[1].Access != "read_write" {
				t.Fatalf("unexpected graph: %s", raw)
			}
			dir := t.TempDir()
			output("compile", "--bundle", dir, file)
			if string(bundleFile(t, dir, "graph.json")) != raw {
				t.Fatal("graph command and bundle disagree")
			}
			dot := output("graph", "--format", "dot", file)
			for _, want := range []string{"compute -> kernel_0", "double_value", "workgroup 8 x 1 x 1", "storage read_write, group 0 binding 1"} {
				if !strings.Contains(dot, want) {
					t.Fatalf("missing %q in %s", want, dot)
				}
			}
			if strings.Contains(dot, "material -> vertex") != (tc.material != "") ||
				strings.Contains(raw, `"vertex":`) != (tc.material != "") {
				t.Fatal("unexpected raster stages", dot)
			}
			if tc.material == "" && run([]string{"graph", file, "Wet"}) == nil {
				t.Fatal("material selection accepted on kernel-only input")
			}
		})
	}
}
