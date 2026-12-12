# Cinema helpers

`materiallib.Cinema` collects the math a post-processing pass or a stylized
mesh material needs: AgX tone mapping, sRGB encoding and dithering, a bloom
prefilter, vignette and edge grading, sample taps and optics, anti-aliased
woven and brushed patterns, a fixed studio environment and a cloth sheen term.
Color inputs and outputs are linear RGB unless a row says otherwise.

```go
result, err := materiallib.Compile(source, selena.CompileOptions{}, materiallib.Cinema)
```

```sh
selena artifact -modules cinema materials/grade.sel
```

In a GoSX app, add the module to `gosx.config.json`:

```json
{ "build": { "selena": { "modules": ["cinema"] } } }
```

## Functions

`uv` is a screen or surface coordinate in [0, 1]². "Distance" in the grading
rows is measured from the screen centre in a space where the midpoint of each
screen edge is at distance 1.

| Function | Signature | What it does |
|---|---|---|
| `mlLuminance` | `(c: vec3) -> float` | Rec.709 luminance of linear RGB |
| `mlToneMapAgX` | `(color: vec3) -> vec3` | AgX tone curve; linear scene RGB in, linear display RGB in [0, 1] out |
| `mlToneMapAgXPunchy` | `(color: vec3) -> vec3` | AgX with contrast power 1.35 and chroma scaled by 1.4 |
| `mlLinearToSRGB` | `(c: vec3) -> vec3` | Piecewise sRGB encoding of linear RGB, clamped to [0, 1] |
| `mlLinearToSRGBChannel` | `(c: float) -> float` | The same encoding for one channel |
| `mlIGN` | `(pixelCoord: vec2) -> float` | Interleaved gradient noise in [0, 1) |
| `mlDither8` | `(color: vec3, pixelCoord: vec2) -> vec3` | Adds up to half an 8-bit step of `mlIGN` noise to display sRGB |
| `mlSoftThreshold` | `(color: vec3, threshold: float, knee: float) -> vec3` | Bloom prefilter: keeps color above `threshold` with a quadratic knee |
| `mlWarmHalation` | `(bloom: vec3, strength: float) -> vec3` | Adds a red-orange glow scaled by bloom luminance |
| `mlVignette` | `(uv: vec2, strength: float, softness: float) -> float` | Brightness factor, 1 near the centre and `1 - strength` at distance 1.35 |
| `mlVogelDisk` | `(index: float, count: float, angleOffset: float) -> vec2` | Tap `index` of a golden-angle spiral on the unit disk |
| `mlBeerLambert` | `(absorption: vec3, distance: float) -> vec3` | Transmittance `exp(-absorption * distance)` |
| `mlFresnelDielectric` | `(cosTheta: float, ior: float) -> float` | Schlick reflectance of a dielectric |
| `mlWeaveAA` | `(uv: vec2, freq: float) -> float` | Plain-weave height in [0, 1], filtered by screen-space derivatives |
| `mlTwillAA` | `(uv: vec2, freq: float) -> float` | Diagonal twill ridge height in [0, 1] |
| `mlHerringboneAA` | `(uv: vec2, freq: float) -> float` | Herringbone rib height in [0, 1] |
| `mlBrushedGrainAA` | `(uv: vec2, freq: float, stretch: float) -> float` | Fine grooves along U in [0, 1] |
| `mlFilteredWave` | `(phase: float, width: float) -> float` | `sin(phase)` faded out as `width` (phase change per pixel) grows |
| `mlFilteredPulse` | `(x: float, halfWidth: float, width: float) -> float` | Share of a pixel `width` wide covered by one line centred at `x = 0` |
| `mlFilteredLines` | `(x: float, halfWidth: float, width: float) -> float` | Share of a pixel covered by lines on every whole number of `x`; settles at `2 * halfWidth` far away |
| `mlFilteredGrooves` | `(x: float, inner: float, outer: float, width: float) -> float` | Signed side of grooves on every whole number of `x`: +1 and -1 on the two walls, 0 once a pixel holds a whole groove |
| `mlLineAA` | `(x: float, halfWidth: float) -> float` | `mlFilteredPulse` with the pixel width from `fwidth(x)` |
| `mlLinesAA` | `(x: float, halfWidth: float) -> float` | `mlFilteredLines` with the pixel width from `fwidth(x)` |
| `mlGroovesAA` | `(x: float, inner: float, outer: float) -> float` | `mlFilteredGrooves` with the pixel width from `fwidth(x)` |
| `mlVelvetNap` | `(uv: vec2, scale: float) -> vec2` | Smooth slope offset in about [-1, 1] per axis for a pile-like normal tilt |
| `mlStudioIBL` | `(dir: vec3, keyDir: vec3, rimDir: vec3) -> vec3` | Radiance of a fixed studio environment along `dir` |
| `mlSplitTone` | `(color: vec3, shadowTint: vec3, highlightTint: vec3) -> vec3` | Multiplies dark areas by `1 + shadowTint` and bright areas by `1 + highlightTint` |
| `mlPeripheryGrade` | `(color: vec3, uv: vec2, amount: float, tint: vec3) -> vec3` | Desaturates and tints the outer screen by `amount` |
| `mlEdgeTint` | `(color: vec3, uv: vec2, strength: float, tint: vec3) -> vec3` | Blends `tint` over the screen edge, at most 0.36 of the way |
| `mlClothSheen` | `(baseColor: vec3, sheenColor: vec3, nDotV: float, occlusion: float) -> vec3` | Albedo and grazing sheen, both scaled by ambient occlusion |

The grading helpers use fixed thresholds: `mlSplitTone` 0.05 to 0.42
(shadows) and 0.54 to 0.94 (highlights) in luminance, `mlPeripheryGrade` 0.26 to
1.15 and `mlEdgeTint` 0.54 to 1.24 in screen distance. A material that needs
other thresholds should write its own `mix`.

`mlAgXInset`, `mlAgXOutset`, `mlAgXContrast` and `mlAgXCore` are the internal
steps of the AgX functions. The AgX constants come from the "Minimal AgX
implementation" by Benjamin Wrensch (MIT license); AgX itself is by Troy
Sobotka.

## Post material

A full-screen grade: tone map, vignette, edge tint, sRGB encoding and dither.

```selena
material Grade kind post {
    param exposure : float = 1.1
    param vignetteStrength : float = 0.2

    surface(geo) -> color {
        let raw = sceneColor(geo.uv).rgb * exposure
        let bloom = mlWarmHalation(mlSoftThreshold(raw, 1.0, 0.5), 0.3)
        let mapped = mlToneMapAgX(raw + bloom * 0.25) * mlVignette(geo.uv, vignetteStrength, 0.55)
        let edged = mlEdgeTint(mapped, geo.uv, 0.5, vec3f(0.1, 0.1, 0.12))
        let pix = geo.uv * sceneSize()
        let display = mlDither8(mlLinearToSRGB(edged), pix)
        return rgb(display.x, display.y, display.z, 1.0)
    }
}
```

## Surface pattern

A woven pattern that darkens the grooves, with a pile-like tilt of the shading
normal. The pattern functions use `fwidth`, so call them from a fragment surface.

```selena
material Cloth {
    param baseColor : color = rgb(0.4, 0.45, 0.6)
    param sheenColor : color = rgb(0.8, 0.85, 1.0)
    context { cameraPos : vec3 }

    surface(geo) -> color {
        let weave = mlWeaveAA(geo.uv, 48.0)
        let nap = mlVelvetNap(geo.uv, 18.0)
        let n = normalize(geo.worldNormal + vec3f(nap.x, 0.0, nap.y) * 0.08)
        let v = normalize(cameraPos - geo.worldPos)
        let c = mlClothSheen(baseColor * (0.7 + 0.3 * weave), sheenColor, dot(n, v), weave)
        return rgb(c.x, c.y, c.z)
    }
}
```

## Limits

- The pattern helpers need screen-space derivatives and are fragment-only.
- `mlPeripheryGrade` is not zero at the centre: at `amount` 1 it still mixes
  13.5% (0.15 × 0.90) toward `luminance * tint` there. The weight rises to 64%
  (0.71 × 0.90) at distance 1.15 and beyond. The weight is linear in `amount`.
- `mlStudioIBL` is a fixed analytic environment, not a sampled cube map.

## Cloth example

`examples/material-library/cinema-cloth.sel` builds a silk surface with `mlTwillAA`.
It mixes emerald warp and burgundy weft and adds gold thread on ridge crests.
It perturbs the normal from twill height and adds studio bounce and grazing sheen.
Call `mlTwillAA` in uniform control flow because it uses `fwidth`.
`mlWeaveAA` is the plain weave alternative with the same rule.

## Post grade example

`examples/material-library/cinema-grade.sel` is a post material named `CinemaGrade`.
It samples the linear HDR scene exactly once with `sceneColor(geo.uv)`.
It applies exposure and a slight warm balance in linear space.
It then applies subtle `mlSplitTone` and `mlVignette` and `mlPeripheryGrade`.
It returns the graded RGB with the sampled alpha.
It adds no tone map so the host remains the single display transform.
`mlEdgeTint` is the separate edge-blend helper in the table above; this
post example uses `mlPeripheryGrade`, not `mlEdgeTint`.

## Run

```sh
go run ./cmd/selena check -modules cinema examples/material-library/cinema-grade.sel
go run ./cmd/selena shaders -modules cinema --validate examples/material-library/cinema-cloth.sel
go run ./cmd/selena shaders -modules cinema --validate examples/material-library/cinema-grade.sel
```
