# Legacy Go compiler and GoSX integration

This reference covers applications using the older Go API. For new Kuda
applications, [compile Selena with Kuda](kuda.md). The legacy CLI no
longer builds Kuda packages. Use `kuda selena` with the integrated compiler
or `kuda run adapter/kuda/compiler --` with stock Kuda.

## Materials in GoSX

GoSX scenes are authored once (Go/JSX → `scene.IR`) and already render everywhere
through that one contract. There are two material tiers today:

- **Standard / lit materials** are *structured props* (color, roughness, metalness,
  maps). Every target renders them with its own built-in shader, so they already
  work on WebGL, WebGPU, SceneKit, and GLES with zero extra work. This tier is
  seamless.
- **Custom shaders** fall off a cliff: you hand-write **GLSL *and* WGSL** (and
  mobile gets nothing), and GoSX's WebGPU *honesty gate* then degrades any backend
  you didn't hand-author. The moment you want a look beyond the standard material,
  the cross-target story breaks and you're maintaining four shader dialects by hand.

Selena closes that cliff. It extends the seamless property of the standard
material to *custom* looks: author in one high-level language, lower to a neutral
shader IR, and let target emitters produce WGSL / GLSL / Metal / GLSL-ES.

## Material pipeline

```
  material.sel                          (author once — grammargen-defined DSL)
      │  parse  (gotreesitter / grammargen, the same engine behind .gsx)
      ▼
  Selena AST
      │  lower
      ▼
  Selena IR        ← the neutral, typed shader graph (the heart of the project)
      │
      ├── emit/wgsl  → WGSL        ┐ browser + GoSX desktop (Chromium / WebView2)
      ├── emit/glsl  → GLSL        ┘   via 16a-scene-webgpu.js / 16-scene-webgl.js
      ├── emit/metal → Metal (MSL) ┐ mobile via gosx-native
      └── emit/gles  → GLSL ES     ┘   SceneKit (iOS) / GLSurfaceView (Android)
```

## Target map

The shipping surfaces collapse to **two shader worlds**:

| Surface | Shell | Renderer | Selena emits |
|---|---|---|---|
| Browser | — | JS runtime (`16a` WebGPU / `16` WebGL) | **WGSL + GLSL** |
| Desktop | GoSX `desktop/` (Win32 + WebView2, no cgo) | *same JS runtime in Chromium* | **WGSL + GLSL** (shared with browser) |
| Mobile | `gosx-native` (SwiftUI / Compose) | SceneKit (iOS) / GLES (Android) | **Metal + GLSL-ES** |

Because browser and desktop are both Chromium, emitting WGSL alongside GLSL lights
up WebGPU on *both* at once — which is exactly how "reach WebGPU the same way we
reach WebGL" stops being a feature chase and falls out of the compiler.

## Try it

```sh
go test ./...
go run ./cmd/selena check examples/textured.sel
go run ./cmd/selena inspect examples/tinted.sel Tinted
go run ./cmd/selena inspect examples/defaults.sel
go run ./cmd/selena emit wgsl examples/directional-diffuse.sel
go run ./cmd/selena artifact -o - -targets wgsl,gles examples/tinted.sel
go run ./cmd/selena demo /tmp/selena-textured.html textured
go run ./cmd/selena demo /tmp/selena-defaults.html defaults
```

Open the generated demo HTML in Chrome to compare the WGSL/WebGPU path with the
GLSL/WebGL path from the same `.sel` material.

See [docs/language-guide.md](language-guide.md) for copy-pasteable material
patterns, supported types, defaults, host packing, and diagnostics. See
[docs/compatibility.md](compatibility.md) for the current backend and host
descriptor contract, and
[docs/standard-material-interop.md](standard-material-interop.md) for the
PBR/standard-material boundary.

The opt-in [`materiallib` package](material-library/README.md) provides typed
BRDF, procedural, shape, normal and effect helpers authored in Selena. Use its
functions with the GoSX adapter or compile a material with `materiallib.Compile`. Unused helpers add no
shader source and the host binding descriptor stays unchanged.

The `lighting` module lets a mesh material read the scene's lights, cascaded
directional shadows and fog through the renderer's
[scene lighting block](engine-inputs.md#scene-lighting); see
[lighting.md](material-library/lighting.md) and `examples/scene-lit.sel`.

The `cinema` module adds tone mapping, dithering, bloom, vignette and grading
helpers for post materials, plus anti-aliased woven patterns and a studio
environment for mesh materials; see
[cinema.md](material-library/cinema.md).

Mesh materials can optionally expose a linear `specular(geo) -> color` companion.
`CompileOptions{SpecularMRT: true}` adds typed color/specular MRT artifacts while
keeping the ordinary artifacts intact; omitted companions write zero. See the
[output and host contract](compatibility.md#optional-linear-specular-output-mrt).

## Use as a library

```go
src, err := os.ReadFile("examples/textured.sel")
if err != nil {
    return err
}
res, err := selena.Compile(src, selena.CompileOptions{})
if err != nil {
    return err
}
wgsl, _ := res.Artifact(selena.TargetWGSL)
fmt.Println(res.Layout.UniformBlock.Size, len(wgsl.Source))
```

`CompileOptions{}` emits WGSL, GLSL, Metal, and GLES in a deterministic order.
Set `Material` to choose a named material from a file, or pass
`Targets: []selena.Target{}` to parse and lower without emitting shader source.
Use `bindings.PackUniforms(res.Layout, values)` to fill the generated std140
uniform block without hand-packing `vec3` tails or `mat3` column strides.
`bindings.PackUniformsWithDefaults` also fills omitted uniform fields from
descriptor defaults declared in `.sel`.
The compile-result types (`Target`, `CompileOptions`, `FragmentArtifact`,
`Artifact` and `Result`), the `Target` constants and the `AllTargets` function
live in the `result` package, which imports only `bindings`, `hir` and `ir`. A
program that only reads or passes along compile output, such as a browser WASM
module that loads artifacts compiled ahead of time, can import
`m31labs.dev/selena/result` instead of the root package and so avoid linking
the parser, the tree-sitter grammar, the lowerer and the emitters. The root
package re-exports every name in `result` (`selena.Result` is `result.Result`),
so existing code compiles unchanged and values pass between the two packages
without conversion. A test in `result/` fails if its import closure reaches the
compiler.
Compile failures that can be tied to source return `*selena.CompileError` with
diagnostic codes and 1-based line/column ranges. The CLI renders those ranges
as annotated snippets with fix-oriented hints, and common syntax errors include
expected-token context.
Authored params and locals are rejected before emission when they collide with
shader keywords, generated symbols, or Selena stdlib builtins.
Mesh and general materials may author a full `vertex() -> vec4` stage — the
author computes the clip-space position and writes any declared varyings, and
`vertex(geo) -> vec4` reads the raw `position`/`normal`/`uv` attributes. Points,
post, screen, and feedback materials reject an authored vertex stage with a diagnostic.
Mesh materials with an authored vertex stage may also declare `instance name : type`
attributes and read `instanceIndex` to draw many instances in one call; see the
Instancing section of the language guide.
A separate composing hook — `vertex(geo) { ... }` that mutates geometry while
the default derived-field and interpolant pipeline still runs — is not
implemented yet.

## Build-time artifacts

Compile once at build time and ship the result. An artifact file holds, for
every material in one `.sel` source, the binding layout and the shader for each
target, plus the source's SHA-256, the build options, the language version and
the Selena version that wrote it:

```sh
selena artifact -targets wgsl,gles -modules lighting materials/rock.sel   # writes materials/rock.sel.json
selena artifact -check materials/rock.sel                                 # fails when the file is stale
```

The same source, options and Selena version always produce the same bytes.
Package `artifact` decodes a file and converts a material to a `result.Result`;
it imports only `bindings`, `hir`, `ir` and `result`, so a browser WASM module
can load compiled materials without linking the parser, the tree-sitter grammar,
the lowerer or the emitters (a test fails if that changes). Package
`artifact/builder` writes files (`builder.Build`) and checks a shipped file
against its source (`builder.Check`, which returns a `*builder.StaleError` when
the source hash differs or the linked compiler emits a different layout or
shader; a new Selena version that emits the same output is not stale).

```go
file, err := artifact.Decode(data)
if err != nil {
    return err
}
res, err := file.Result("Rock") // "" selects the file's default, the last material
wgsl, _ := res.Artifact(result.TargetWGSL)
```

GoSX runs this step in `gosx build` and loads the files with
`scene.MaterialFromSelenaArtifact`.

## How it plugs into GoSX

- **Grammar engine:** `gotreesitter` + `grammargen` — the same stack that builds
  `.gsx` (Go+JSX) and `.swift.gsx` (Swift+JSX). The Selena DSL is the natural
  third member of that family.
- **Scene contract:** the Selena IR is the source of truth for a material; the
  per-backend string slots already present on `gosx/scene.IR`'s `IRMaterial`
  (`CustomVertexWGSL`, `CustomFragment`, …) become *emitter outputs* rather than
  authoring inputs.
- **Honesty gate:** GoSX already models "which backends can serve this material,"
  so partial emitter coverage degrades gracefully — Selena can ship one emitter at
  a time and the gate handles the rest.

The compiler uses gotreesitter for parsing and Prism for shader types. The
The current Kuda compiler does not import these packages.


## Legacy Go tools and other targets

The commands below refer to the legacy compiler.

The built-in catalog includes tiled scan, reduction, compaction and sorting,
skinning, culling, hierarchical depth, particles, FFT, ocean, wake and
deformation kernels. Allocate buffers according to each kernel's contract.
For example, `scan` reads `input` and writes inclusive prefix sums to
`output` in independent groups of 64 unsigned integers. Pad to whole tiles.
A multi-tile global prefix sum needs additional passes.

The [Go API](../pipeline/program.go) returns a checked compute module and
the selected material. `compute/kernelsets.Builtin` returns fresh kernel IR.
Use `compute/run.Run` for explicit CPU execution, and `kuda.Link` in
[`legacy/kuda`](../legacy/kuda/) for a WebGPU plan. `kuda.LinkEffect` and
`kuda.LinkPostChain` expose simulation and post-processing passes. The host
owns ping-pong swaps and render targets. Auxiliary post inputs and tunable
parameters remain descriptor metadata where a pass has no corresponding WGSL
binding.

```sh
mkdir -p bin/legacy
go build -o bin/legacy/selena ./cmd/selena
export PATH="$PWD/bin/legacy:$PATH"
selena check examples/kuda/pulse.sel
selena graph --format dot examples/kuda/pulse.sel
selena shaders --target wgsl --out dist/sources examples/kuda/pulse.sel
selena kernels --target wgsl --out dist/kernels examples/kuda/pulse.sel
selena compute emit wgsl examples/kuda/pulse.sel
selena emit metal examples/kuda/pulse.sel
selena compile --bundle dist/shaders --validate-shaders examples/kuda/pulse.sel
selena compute spirv -o dist/advance.spv examples/kuda/pulse.sel
selena spirv -o dist/pulse.spv examples/kuda/pulse.sel
selena bindgen -lang kuda -o dist/uniforms.kd examples/defaults.sel
```

`selena emit` selects the material in a mixed source. `selena compute emit`
selects compute and supports WGSL, Metal, GLSL compute and the WebGL2 gather
subset. Use `-kernel` for one entry. `selena shaders` writes both stages and
`selena kernels` writes compute only. `selena graph` includes the resource
bindings for compute kernels. SPIR-V output requires `naga` and
`spirv-val`. `selena artifact` retains the material-only v1 format.
Use `selena compile --bundle` for both stages.


## Rendering scope

The built-in surface host uses interleaved position, normal and UV attributes,
a 208-byte frame block, direct and ambient lighting, and a single color
attachment. `plan.defaultFrame` supplies initial frame data. See the
[packing offsets](../legacy/kuda/surface/surface.go) for camera and lighting
updates. Transmission and dispersion are approximations. Environment lighting,
scene refraction and shadows require a custom host. The browser adapter
targets WebGPU. Native applications can consume Metal or SPIR-V output.
