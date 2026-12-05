# Changelog

## Unreleased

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
