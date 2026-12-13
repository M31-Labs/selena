# Changelog

## Unreleased

## v0.10.0

- Add `bindings.ParseHexColor`, a zero-allocation hex color parser supporting
  `#rgb`, `#rgba`, `#rrggbb` and `#rrggbbaa` with sRGB-to-linear decoding,
  plus uniform buffer layout and packing refinements.
- Add surface vertex displacement emission across WGSL, GLSL and GLSL ES
  (`surface_displace_test.go`, `lower/surface.go`).
- Expand `materiallib` standard modules: `effects.sel` (`mlShockwaveOffset`,
  `mlScanlineMask`, `mlEnergyPulse`, `mlFresnelRim`), `surface.sel`
  (`mlTriplanarWeights` normalization fallback, `mlParallaxOffset`,
  `mlHeightBlend`, 6-arg `mlIridescentClearcoat` alongside
  `mlIridescentCoat`), plus `cinema.sel`, `procedural.sel` and `shapes.sel`
  helpers.

## v0.9.0

- Add native `faceForward` and `inverseSqrt` across WGSL, Metal and both
  GLSL targets. Check the vector widths and scalar index ratio of `refract`.
- Emit counting loops with WebGL 1 compatible increment and decrement operators.

- Add `else if`, `continue` and compound arithmetic and bitwise assignments.
  Local array updates evaluate their subscript once.
- Keep branch and loop locals inside their blocks. Reject loop updates
  targeting a different variable and arithmetic that mixes integers with
  floats without an explicit conversion.

## v0.8.0

- Add `srgb8(r, g, b)` and `srgb8(r, g, b, a)` for compile-time conversion of
  whole-number 0-255 sRGB swatches to linear values.
- Add one-argument splats for `vec2`/`vec2f`, `vec3`/`vec3f` and
  `vec4`/`vec4f`, including vector defaults such as `vec2(1.0)` and
  `vec3f(0.25)`.
- Add `saturate(x)` as shorthand for `clamp(x, 0.0, 1.0)` on a `float` or
  `vec2`/`vec3`/`vec4`.
- Keep the v1 surface layout when a shader reads v2 fields without writing a new lobe.
- Extend editor support for surface materials, color swatches and Cinema helpers.
- Add `-modules` linking for `emit`, `check`, `inspect`, `graph`, `shaders`
  and `compile`, and validation via `check-wgsl`, `shaders --validate`,
  `compile --validate-shaders` and `artifact -check`.
- Add the opt-in `textile` material-library module (`-modules textile`) with
  `mlBoundHemAA`, `mlTopstitchAA` and `mlClothNapAA`.
- Add a silk surface and a post-processing example using the Cinema module.
- Correct storage-texture errors in `wgslcheck`.
- Fix WGSL uniform arrays of `float`, `int`, `uint` and `vec2`. The emitter
  wrote `array<f32, N>` and `array<vec2<f32>, N>` in the uniform block, which
  has a 4 or 8 byte stride. The descriptor reports 16 bytes, so a host that
  packed at the descriptor stride made the shader read the wrong elements, and
  naga rejects the struct ("array stride 4 is not a multiple of the required
  alignment 16"). Elements are now `array<vec4<T>, N>` and reads use `.x` or
  `.xy`, as the Metal target already did. The descriptor does not change.
  Hosts that packed at the descriptor stride need no change. A host that worked
  around the bug by declaring `array<vec4, N>` params is unaffected. A host that
  read the WGSL text to find a narrow array's stride must now expect 16.

## v0.7.2

- Publish the versioned Surface ABI v2 contract for material hooks.
- Add the `cinema` material-library module: AgX tone mapping, sRGB encoding and
  dithering, bloom prefilter, vignette and screen-edge grading, anti-aliased
  woven and brushed patterns, a studio environment function and a cloth sheen term.
- Add box-filtered lines to the `cinema` module: `mlFilteredPulse`,
  `mlFilteredLines` and `mlFilteredGrooves` (the signed side of a groove, for
  a bevel normal), with `mlLineAA`, `mlLinesAA` and `mlGroovesAA` taking the
  pixel width from screen-space derivatives. A grout line, an inlay, a bevel or
  a row of ribs drawn with them dims with distance and does not break into
  dashes or moire.
- Add the `wgslcheck` package, a token-level lint for WGSL source that reports
  reserved words used as identifiers, duplicate declarations and bindings, WebGPU
  resource limits and stage-invalid constructs. It is not a full validator.

## v0.7.1

- Accept trailing commas in function parameter lists and calls.

## v0.7.0

- Add named fragment outputs and fragment depth for mesh and screen materials.
  Declare up to four typed color attachments, optionally choose their locations,
  and return all values with `Fragment(...)`. Descriptors expose `fragmentOutputs`
  and `writesDepth`. Existing single-color shaders and descriptors are unchanged.
- Emit MRT and depth for WGSL, GLES 3 and Metal, and for WebGL 1 through
  `WEBGL_draw_buffers` and `EXT_frag_depth`. Integer outputs require a modern
  target; explicitly requesting WebGL 1 reports an error.

## v0.6.3

- Accept scientific notation, leading-dot decimals, and block comments.
- Preserve source positions in syntax diagnostics when comments contain code.

## v0.6.2

- Allow post materials to sample additional 2D textures, including bloom and
  masks, with matching binding descriptors for WGSL, WebGL, GLES and Metal.
