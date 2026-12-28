# Contributing to Selena

The [Kuda compiler](adapter/kuda/compiler/) emits WGSL, Metal and a shared
binding descriptor. Keep shader semantics, layout and command generation
in Kuda. The browser bridge connects generated WASM to WebGPU.

## Good First Areas

- Add `.sel` examples that cover one material feature clearly.
- Improve diagnostics with precise source locations and actionable wording.
- Expand emitter conformance tests, especially for texture and uniform binding.
- Add focused `.sel` cases under `testdata/conformance` when a language feature
  should compile on every backend.
- Add docs for host integration and material authoring patterns.
- File compatibility reports for real WebGPU, WebGL, Metal, or GLES targets.

## Development

Use stock Kuda 0.13. Install Naga and SPIR-V Tools for the full shader checks.

```sh
kuda run adapter/kuda/compiler -- --self-test
kuda run adapter/kuda/testdata/portable/check.kd -- --validate
kuda run serve.kd -- tide check
```

The portable test finds all top-level `.sel` files in `testdata/conformance`.
Each one must compile with an empty PATH, pass WGSL and SPIR-V validation
and produce a package that Kuda can build for WASM. Keep negative examples
in the diagnostics directory.

For legacy compiler and adapter work, see the [Go reference](docs/legacy-go.md).

## Pull Requests

Keep changes focused and include tests for compiler behavior. For emitter
changes, add an assertion around the emitted source and prefer a validation path
that compiles the shader when tooling is available.
