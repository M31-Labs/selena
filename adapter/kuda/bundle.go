package kuda

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"m31labs.dev/selena/bindgen"
	"m31labs.dev/selena/pipeline"
)

//go:embed stdlib/selena.kd
var commands string

//go:embed device.mjs
var device []byte

//go:embed runtime.mjs
var runtime []byte

// Bundle is a standalone Kuda package and its WebGPU adapter. No Go
// compiler, filesystem or JavaScript imports are required by the WASM.
type Bundle struct {
	Plan  Plan
	Files map[string][]byte
}

// Generate specializes the Kuda command encoder for the selected entry points.
// The frame helper dispatches one grid per kernel in source order. A Kuda
// application can call Dispatch and Draw directly for custom pass sequences.
func Generate(p pipeline.Program) (Bundle, error) {
	return generate(p, false)
}

// GenerateStdlib imports the Kuda compiler's built-in std.selena. Use
// Generate to include a local copy for older compilers.
func GenerateStdlib(p pipeline.Program) (Bundle, error) {
	return generate(p, true)
}

func generate(p pipeline.Program, stdlib bool) (Bundle, error) {
	plan, err := Link(p)
	if err != nil {
		return Bundle{}, err
	}
	data, err := json.Marshal(plan)
	if err != nil {
		return Bundle{}, err
	}
	files := map[string][]byte{
		"kuda.toml":  []byte("[package]\nname = \"selena\"\nversion = \"0.1.0\"\n\n[targets]\nenabled = [\"bin\", \"wasm32\"]\n"),
		"plan.json":  data,
		"device.mjs": bytes.Clone(device),
		"selena.mjs": bytes.Clone(runtime),
	}
	if plan.Layout != nil {
		binding, err := bindgen.GenerateKudaLayout(*plan.Layout, bindgen.Options{PackageName: "selena", TypeName: "Uniforms"})
		if err != nil {
			return Bundle{}, err
		}
		files["bindings.kd"] = binding.Code
	}
	if !stdlib {
		files["commands.kd"] = []byte(strings.Replace(commands, "pkg std.selena", "pkg selena", 1))
	}
	files["pipeline.kd"] = frameSource(plan, stdlib)
	return Bundle{Plan: plan, Files: files}, nil
}

func frameSource(p Plan, stdlib bool) []byte {
	var b bytes.Buffer
	b.WriteString("pkg selena\n\n")
	prefix := ""
	if stdlib {
		b.WriteString("import std.selena as shader\n\n")
		prefix = "shader."
	}
	b.WriteString(`@export("selena_plan")
func Plan() -> []u8 {
    return @embed_bytes("plan.json")
}

`)
	if p.Layout != nil && p.Layout.UniformBlock.Size > 0 {
		b.WriteString(`@export("selena_defaults")
func Defaults(mut dst: []mut u8) -> bool {
    var value: Uniforms
    DefaultUniforms(&mut value)
    return PackUniforms(&value, dst)
}

`)
	}
	n := 0
	if p.Compute != nil {
		n = len(p.Compute.Kernels)
	}
	if p.Render != nil {
		n++
	}
	fmt.Fprintf(&b, "const FrameBytes: usize = %d\n\n", 20*n)
	b.WriteString(`// Grid dimensions count invocations. The last group may be partial.
@export("selena_frame")
func Frame(mut dst: []mut u8, width: u32, height: u32, layers: u32, vertices: u32, instances: u32) -> usize {
    if dst.len < FrameBytes { return 0 }
`)
	// Validate every grid before writing the first record. The final
	// dispatch and draw can use one checked reservation.
	if p.Compute != nil && len(p.Compute.Kernels) > 1 {
		for _, k := range p.Compute.Kernels {
			d := k.WorkgroupSize
			fmt.Fprintf(&b, "    if !%sGridFits(width, height, layers, %d, %d, %d) { return 0 }\n", prefix, d[0], d[1], d[2])
		}
	}
	pos := "0"
	if p.Compute != nil {
		for i, k := range p.Compute.Kernels {
			d := k.WorkgroupSize
			args := fmt.Sprintf("dst, %s, %d, width, height, layers, %d, %d, %d", pos, i, d[0], d[1], d[2])
			if i == len(p.Compute.Kernels)-1 {
				if p.Render == nil {
					fmt.Fprintf(&b, "    return %sDispatchGrid(%s)\n", prefix, args)
				} else {
					fmt.Fprintf(&b, "    return %sDispatchGridDraw(%s, vertices, instances, false)\n", prefix, args)
				}
				break
			}
			pos = fmt.Sprintf("pos%d", i)
			fmt.Fprintf(&b, "    let %s = %sDispatchGrid(%s)\n    if %s == 0 { return 0 }\n", pos, prefix, args, pos)
		}
	} else {
		fmt.Fprintf(&b, "    return %sDraw(dst, 0, vertices, instances)\n", prefix)
	}
	b.WriteString("}\n")
	return b.Bytes()
}

// WriteDir publishes a complete bundle in a fresh directory. Never merge
// generated sources with application code or leave stale bindings behind.
func (b Bundle) WriteDir(dir string) error {
	dir = filepath.Clean(dir)
	if _, err := os.Lstat(dir); err == nil {
		return fmt.Errorf("output directory %q already exists", dir)
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(dir), ".selena-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	var names []string
	for name := range b.Files {
		if !filepath.IsLocal(name) || filepath.Base(name) != name {
			return fmt.Errorf("invalid bundle file %q", name)
		}
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(tmp, name), b.Files[name], 0644); err != nil {
			return err
		}
	}
	return os.Rename(tmp, dir)
}
