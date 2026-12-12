# Cinema helpers

The cinema module is opt in through `materiallib.Cinema`.
Only helpers called from a material are emitted.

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
It then applies subtle `mlSplitTone` and `mlVignette` and `mlFocusRingGrade`.
It returns the graded RGB with the sampled alpha.
It adds no tone map so the host remains the single display transform.

## Run

```sh
go run ./cmd/selena check -modules cinema examples/material-library/cinema-grade.sel
go run ./cmd/selena shaders -modules cinema --validate examples/material-library/cinema-cloth.sel
go run ./cmd/selena shaders -modules cinema --validate examples/material-library/cinema-grade.sel
```

Mac native verification is separate from these checks.
