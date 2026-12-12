# Textile helpers

`materiallib/modules/textile.sel` is an opt-in, fragment-only module.
Lengths are in UV units across a panel mapping to `[0, 1]`², centred on
`(0.5, 0.5)`, except counts/frequencies as noted. Helpers use `fwidth`:
call them in uniform control flow only, never in divergent branches or
vertex code.

`pbr` and `with*` are builtins; no `surface` module is needed:

```sh
selena artifact -targets wgsl,gles -modules textile materials/cloth.sel
```

## Helpers

| Helper | Returns | Units and limits |
| --- | --- | --- |
| `mlBoundHemAA(uv, width)` | `float` in `[0, 1]` | 1 inside the bound hem band, from the outer panel edge inward by `width` UV units; 0 in the interior and outside. Corner radius equals `width` UV units. `width` is clamped to `[0, 0.48]` UV. The edge is feathered by `max(half a pixel footprint, 1e-4 UV)`. |
| `mlTopstitchAA(uv, inset, count, threadWidth)` | `float` in `[0, 1]` | Dashed topstitch along the rectangle `inset` UV units from the nearest panel edge; `inset` is clamped to `[0, 0.48]` UV. `count` is stitch periods per edge (clamped to at least 1, not a length). `threadWidth` is the full thread width in UV units. As the footprint approaches one period per pixel the dashes fade to their 0.6 mean duty, so minified stitching converges instead of sparkling. |
| `mlClothNapAA(uv, frequency)` | `float` in `[0, 1]`, centred on 0.5 | Fine fibre nap. `frequency` is nap cycles per UV unit (the source suggests roughly 64–512 for physical fibre on a panel). Amplitude fades to the 0.5 mean as the footprint grows past about 1 px per cycle. |

`uv` is the panel UV in `[0, 1]` for all three helpers; the panel is assumed
to map to the full `[0, 1]` square, with the hem and stitching centred on
`(0.5, 0.5)`.

## Example

Colors are designer sRGB 8-bit triples via `srgb8(r, g, b)`, which converts
to linear; do not divide by 255 by hand.

```selena
material ClothPanel {
    surface(geo) -> Surface {
        let hem = mlBoundHemAA(geo.uv, 0.045)
        let stitch = mlTopstitchAA(geo.uv, 0.028, 36.0, 0.006)
        let nap = mlClothNapAA(geo.uv, 180.0)

        let rust = srgb8(122, 56, 46)
        let cream = srgb8(232, 214, 188)
        let stitchColor = rust * 0.55

        let tinted = mix(rust, cream, hem * 0.85)
        let stitched = mix(tinted, stitchColor, stitch)
        let base = stitched * (0.96 + 0.08 * nap)
        let roughness = mix(0.92, 0.82, max(hem, stitch))

        return pbr(base, roughness, 0.0)
    }
}
```

Compile with the command above. Artifact compilation is not native
execution evidence.
