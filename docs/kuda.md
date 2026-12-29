# Compile Selena shaders with Kuda

[ScenePaint](../examples/kuda/scene.sel) renders two moving triangles, a grid
or overlapping stacks through Kuda's `std.scene3d` GPU runtime. Switch modes
in the browser to see how Kuda groups objects and how many bytes it sends
each frame.

## Sculpt with Kuda code

Write a Kuda function over [`geometry.Sculptor`](../adapter/kuda/geometry/sculptor.kd).
The [example](../examples/kuda/sculpt/edits/shape.kd) measures the visible
surface, protects a region and tapers a crease with a loop. Then it fits
two constraints together. A smaller depth moves a point toward the eye.

```kd
func Shape(s: &mut geometry.Sculptor) -> bool {
    let left = s.Probe(450.0, 512.0)
    let right = s.Probe(574.0, 512.0)
    if !left.valid || !right.valid { return false; }
    let targets = [
        geometry.DepthTarget.{ x: 450, y: 512, radius: 150, depth: left.depth },
        geometry.DepthTarget.{ x: 574, y: 512, radius: 150, depth: right.depth-0.006 }
    ]
    return s.Fit(targets[..], 1.0e-8)
}
```

Run the supplied example with the self-hosted Kuda CLI. Give each export
a fresh directory. The dry run performs the same edits in memory and
prints JSON. It leaves the input intact.

```sh
kuda run examples/kuda/portrait -- dist/base-mesh --base --front --ply
kuda run examples/kuda/sculpt -- dist/base-mesh/portrait.ply --dry-run
kuda run examples/kuda/sculpt -- dist/base-mesh/portrait.ply dist/sculpt --exr=2048
kuda run examples/kuda/portrait -- dist/edited --sculpt --ply --animate --usd
```

The standalone example writes `sculpt.ply`, `report.json` and optionally
`sculpt.exr`. The last command calls the same `Shape` before applying static
pins or generating expression targets and Selena passes. With the same
source geometry and no extra pins, `dist/edited/portrait.ply` and
`dist/sculpt/sculpt.ply` contain the same edited rest mesh.

### Choose coordinates and measure the result

Use `s.view` to set an orthographic camera. Its origin is the center of
the near plane. Supply perpendicular unit vectors for right and up.
The ray points along up × right. The view covers a square of width
`span` in model units. The top left is (0, 0) and the center is (512, 512)
regardless of the resolution of the exported map. The example places
the camera at (0, −0.118, 4.25) and uses a span of 3.18 decimeters.

- `s.Probe(x, y)` returns the frontmost hit, triangle number, barycentric
  weights, position, normal and depth. Check `hit.valid` before using it.
- `s.Fit(targets, tolerance)` solves up to 32 depths together. Radii are
  in view pixels. Depths and the absolute tolerance are in model units.
  The solver moves vertices along the view ray, rechecks the triangle
  and depth at every target, and rejects unstable or occluded fits.
  Specify both sides explicitly for a symmetric fit.
- `report.json` records sampled positions, the number of vertices moved
  per brush, maximum motion and the largest depth residual at fit time.
  Probe again after later strokes to test a final dimension.

### Control individual vertices

Use `geometry.BeginSculpt` with mutable positions and normals, triangle
indices, one mask scalar and three scratch vectors per vertex. Supply a
byte buffer for JSON or an empty slice to disable logging. Work on a
copy if you need to keep the original. Check every edit and call
`s.Finish()` before publishing. A failed edit invalidates the session.

| Call | Effect |
|---|---|
| `s.Inflate(x, y, radius, amount)` | Move along vertex normals by a signed amount in view pixels |
| `s.Flatten`, `s.Pinch`, `s.Crease`, `s.Smooth` | Use the same arguments with strength from −1 to 1. Flatten follows the tangent plane. Pinch pulls toward the normal axis. Crease also cuts inward. Smooth averages adjacent triangle corners. |
| `s.Mask(x, y, radius, strength)` | Positive values protect the center. Negative values restore influence. Use `s.ClearMask()` to reset. |
| `s.Stamp(brush)` | Use an explicit center, three support radii, axis and strength in model space. Modes 0 through 5 select inflate, flatten, pinch, crease, smooth and mask. |
| `s.Displace(offsets)` | Supply one signed 3D vector per vertex in model units. Use a separate array. The mask scales each vector. |

Set `s.mirror = true` to reflect brushes across X = 0. Compute your own
symmetry for explicit displacement vectors. To control falloff directly,
write `s.mask[i]` from 0 (fixed) to 1 (editable). The normal update follows
the rotation of the incident triangle fan. Collapsed or reversed faces
fail the stroke. These local checks do not establish global freedom from
self-intersections or certify a manufacturing tolerance.

### Exchange sculpt data

The [PLY reader and writer](../adapter/kuda/geometry/ply.kd) share one
binary little-endian layout. Positions and normals are six doubles per
vertex, followed by triangle lists with one byte for the count and three
signed 32-bit indices. The reader requires that exact header and layout.
PLY carries no animation, materials or unit metadata here. The example
driver reserves room for 500,000 vertices and 1,000,000 triangles.

`--exr=N` accepts a square side from 16 to 2048. The
[OpenEXR](https://openexr.com/en/latest/OpenEXRFileLayout.html) file uses
uncompressed 32-bit float channels. Each covered sample represents the
frontmost input triangle in the final view. The bake interpolates edited
values at that triangle's original barycentric coordinates. This is a
view-dependent data map. Change the camera to capture hidden surfaces.

| Channels | Values |
|---|---|
| `A` | Coverage, 0 or 1 |
| `R`, `G`, `B` | Edited object-space normal X, Y, Z, signed and normalized |
| `Z` | Input depth from the camera plane in model units |
| `displacement.X`, `displacement.Y`, `displacement.Z` | Signed edited position minus input position in model units |

## Sculpt and pose a face

Use the self-hosted Kuda CLI with
[named weights](https://github.com/odvcencio/kuda/commit/159c2465eec57b18279558b8df55f085735fbe95)
from the Selena checkout. The generator, mesh checks, GLB and USD writers
and shader compiler run without a graphics device or modeling application.
Give each run a new output directory.

```sh
kuda run examples/kuda/portrait -- --self-test
kuda run examples/kuda/portrait -- dist/portrait --animate
kuda run examples/kuda/portrait -- dist/rest --base
kuda run examples/kuda/portrait -- dist/laugh --smile=94 --jaw=64 --brow=60 --blink=16 --gaze=72
kuda run examples/kuda/portrait -- dist/wink --wink-left=100 --wink-right=0
kuda run examples/kuda/portrait -- dist/spec --animate --usd \
  --pin-px=512,766,512,798,310,210,205 \
  --contract=0,0.56,-0.042,0.52,0.264,-0.476,0.714,0.162,0.054 \
  --dermis=0.45,0.192,0.098,0.49 --tissue=0.62,0.82,0.70,0.31
```

Each pose control takes a whole percentage from 0 through 100. Gaze 50 looks
straight ahead. The cast layer supplies the neutral head at `/Cast/Liora`.
The shot references it at `/Shot/Liora`. The performance layer sets a 64%
smile, 22% brow lift and 12% jaw opening. `--base` removes that layer. An explicit
`--smile=0` leaves the other controls alone.

| File in the output directory | Use |
|---|---|
| `portrait.glb` | Edit eight sparse position and normal targets, starting weights and an optional animation. Nine material groups share vertex data. |
| `portrait.usda`, `portrait.usdz` | Use `--usd` for a text layer and its self-contained package. Add `--animate` to export UsdSkel blend shapes and weights. |
| `scene.glb` | Share the original neutral geometry across poses in Selena. The shader applies the edits using `stage.kd`. |
| `measurements.json` | Inspect each pin in the rest pose. Pixel pins report the selected vertex and its projected position after GLB encoding. |
| `expression.json` | Inspect each channel's value, winning layer and source path. |
| `stage.kd` | Inspect the resolved input to the renderer. |
| `scene.sel`, `*.sel` | Edit the render graph and inspect the four pass sources. The generator derives `caster.sel` from the portrait's vertex code. |
| `shaders/<pass>/` | Inspect the generated WGSL, Metal, Kuda bindings, defaults and layout for each pass. |

The portable GLB splits gaze into `gazeLeft` and `gazeRight` alongside
`smile`, `blink`, `brow`, `jawOpen`, `winkLeft` and `winkRight`. Left
and right follow the image as you look at the face head-on. Each eye
uses the greater of its wink and the shared blink. Because glTF adds the
weights, the exporter stores only the extra closure on each wink.

`--animate` bakes the [same Kuda performance](../examples/kuda/portrait/motion.kd)
the viewer plays into a 16-second glTF weights track at 60 samples per
second. The last sample repeats the first to close the loop. Omit the flag
to export a posed mesh with no animation. The camera turn stays in the viewer.

The [glTF](https://registry.khronos.org/glTF/specs/2.0/glTF-2.0.html) file
uses vertex colors and material extensions for index of refraction,
specular response, clearcoat and sheen. The [USDZ](https://openusd.org/release/spec_usdz.html)
contains the USDA layer with Y up, 0.1 meters per unit and a
`UsdPreviewSurface` driven by vertex attributes. The GLB root node scales
the same local coordinates by 0.1 to convert them to meters. Static USD bakes the pose.
Animated USD binds the mesh to one fixed joint and animates the same eight
blend shapes. Both formats approximate the Selena look. Linear interpolation
can differ from the shader's curved lid and pupil motion.

### Fit a shape to coordinates

Start with `--base --front` for a neutral view. Supply up to 16 pins and
actuators combined. The example solves all static pins together so moving
one point can leave a nearby anchor fixed.

- `--pin-px=x,y,X,Y,rx,ry,rz` casts through the original 1024 × 1024 front
  view. Coordinates start at the top left and Y increases downwards.
  The nearest corner of the frontmost triangle at `x,y` moves to `X,Y`
  with its depth preserved. All three support radii use the same pixel
  scale, 3.18 model units per 1024 pixels. This option sets `--front`.
- `--pin=x,y,z,X,Y,Z,rx,ry,rz` maps a source point to a target in model
  coordinates. Use equal source and target positions to fix an anchor.
- `--drive=target,x,y,z,dx,dy,dz,rx,ry,rz` adds a local displacement
  to a morph target. `--contract=target,baseX,baseY,baseZ,tipX,tipY,tipZ,radius,strength`
  draws a segment toward its base by a fraction in (0, 1]. Both use
  model units with Y up. Target indices 0 through 7 select smile, blink,
  brow, left gaze, right gaze, jaw, left wink and right wink in order.

Use positive radii. The fit rejects background picks, singular constraints
and loss of precision during packing. A pixel residual measures the selected
rest vertex. A model-space residual measures the continuous field, which may
be between vertices. Large edits can still fold the surface. Inspect the
mesh before using it for simulation.

### Tune the surface

The [portrait shader](../examples/kuda/visage/portrait.sel) evaluates
procedural detail in rest coordinates. The depth pass applies the same
vertex edits as the camera pass. A 2048 × 2048 shadow atlas controls
direct light. The shader writes diffuse light and the two GGX reflection
lobes to separate RGBA16F targets. The [resolve pass](../examples/kuda/visage/resolve.sel)
scatters diffuse light within a depth threshold, adds the sharp reflection
and maps highlights to the display. The four 2048 × 2048 targets, including
camera depth, use 96 MiB before mesh and other allocations.

Keep the `// @pass` comments in order when editing `portrait.sel`. The
portrait generator copies the opening helpers and each shared section
into `caster.sel`. Put new deformations in the shared vertex section
before the light-space projection. Put pigment functions in the color
helpers section. The generator checks the markers as it builds the
shadow pass. They are specific to this example.

Edit `view.transport` in [the Kuda producer](../examples/kuda/visage/main.kd)
to control how light spreads. The first three values set diffusion distances
for red, green and blue in millimeters. At the default 318 mm camera span,
the red distance of 0.61 mm covers about 3.9 pixels on a 2048-wide target.
Update the span in `resolve.sel` when changing the camera or units.

The fourth value sets the projected width of the studio softbox. The
shadow pass measures the gap between a blocker and the receiving surface
along the light ray. A 10 mm gap spans 10/680 of the light's depth range.
At width 0.167, the shader samples the penumbra over a disk of radius
`0.167 × 10/680 × 2048`, about 5 texels. This estimate assumes a flat
receiver and ignores depth bias. Set the width to zero for hard shadows.
Change `--tissue` to adjust skin scattering independently of that width.

Use linear RGB and values from 0 through 1 for these command options
unless a range is given.

| Option | Meaning |
|---|---|
| `--dermis=R,G,B,roughness` | Skin pigment and perceptual roughness from 0.15 to 1 |
| `--tissue=scatter,freckles,pores,blush` | Channel-dependent scattering and local skin detail |
| `--fibers=R,G,B,sheen` | Hair pigment and highlight strength |
| `--iris=R,G,B,pupil` | Iris color and pupil size from 0.15 to 0.72 |
| `--subdivisions=N` | 0, 1 or 2 Catmull-Clark steps on the head cage before fine displacement |
| `--seed=N` | Strand seed from 0 to 65535 |
| `--curl=N`, `--turns=N`, `--clump=N` | Radius from 0 to 0.04 model units, 0 to 8 turns and attraction to the guide |
| `--strand-width=N`, `--flyaway=N` | Width multiplier from 0.35 to 2 and flyaway amount from 0 to 2 |

To reproduce the 16-second studio shot, run the supplied sculpt before
the eight expression targets are built. Keep the seed fixed to compare
lighting changes on the same strands.

```sh
kuda run examples/kuda/portrait -- dist/studio --sculpt --animate --ply --usd \
  --smile=41 --gaze=38 --jaw=0 --brow=5 \
  --dermis=0.46,0.217,0.128,0.48 --tissue=0.74,0.68,0.74,0.36 \
  --iris=0.18,0.088,0.035,0.44 --fibers=0.043,0.017,0.015,0.62 \
  --seed=61 --curl=0.009 --turns=2.7 --clump=0.53 --flyaway=0.95
```

### Preview the live shaders

Use the [integrated SDK](#build-the-compiler) for browser packaging.
Build a fresh driver so it includes the same intrinsics as the generator.
The last command serves the bundle with the self-hosted CLI.

```sh
kuda build --embed budget.kd=adapter/kuda/compiler/kgpu/budget.kd \
  -o dist/selena adapter/kuda/compiler
KUDA="$PWD/bin/kuda" dist/selena --stream dist/studio dist/studio-web
kuda run serve.kd -- --stream dist/studio-web
```

Drag left or right to turn the head. Drag up to smile and open the jaw,
or down to blink.
The arrow keys adjust the pose and Escape restores the authored controls.
The viewer's download button saves the neutral mesh. Use `portrait.glb`
from the export directory for an editable expression.

### Add an expression channel

[The stage](../examples/kuda/portrait/stage.kd) requests seven names in
a single `scene.ResolveWeights` call. Each channel follows references
independently and records its own origin. A zero weight is an authored
value. Omit the weight to inherit. Channel names can include namespaces
such as `face:jaw:open`. The library accepts any finite signed weight.
Choose the range and meaning in the consuming material or character.

The [sculpt](../examples/kuda/portrait/model.kd) builds the head, mouth,
eyes, ears and swept locks. The [groom](../examples/kuda/portrait/groom.kd)
adds tapered strands along the locks and around the silhouette. The
[vertex shader](../examples/kuda/visage/portrait.sel) deforms points in
object space before projection. The
[portable deltas](../examples/kuda/portrait/morph.kd) reproduce its endpoint
positions for glTF. When adding a driver, update both representations.
Use `scene.WeightChanges` for each selected channel together with
`scene.Changes` on the resolved prim. This allows the renderer to keep
the rest mesh resident as the expression changes.

## Compose a scene for rendering and physics

Run these commands in the Selena checkout with the self-hosted Kuda
compiler containing `std.scene` and `std.selena`
([Kuda 8b6c1f5](https://github.com/odvcencio/kuda/commit/8b6c1f53888318cfd41369b17e07b60224e07f3f)
or later). The scene, geometry, measurements and export run in pure Kuda.
Pick new output directories.

```sh
kuda api std.scene
kuda run examples/kuda/turntable -- assembly dist/pair
kuda run examples/kuda/turntable -- assembly dist/plain --base
kuda run examples/kuda/turntable -- assembly dist/light --base --density-kg-m3=2700
kuda run examples/kuda/turntable -- assembly dist/wide --bore-um=36000
```

The [assembly](../examples/kuda/turntable/assembly.kd) defines one grooved
hub at `/Library/Hub`. Two placements reference it at ±50 mm on the X axis.
Both start with a satin brass finish over a substrate of 7,850 kg/m³.
A stronger layer changes the right finish to brushed steel. Use `--base`
to remove that layer. The engineering layer independently overrides the right
bore (even integer, 6,000 to 48,000 µm) or density (1 to 100,000 kg/m³).

| Case | Distinct meshes | Right mass | Changed inputs relative to the base |
|---|---:|---:|---|
| Plain | 1 | 768.681 g | None |
| Default finish | 1 | 768.681 g | Rendering |
| Lower density | 1 | 264.387 g | Physics |
| 36 mm bore | 2 | 687.656 g | Geometry, rendering and physics |

Read `assembly.json` for each value's winning layer and path, per-body
bounds, center of mass, inertia tensor and totals. The mass properties
come from the closed mesh at the selected tolerance. `geometry_rebuilds`
counts shapes regenerated after composing the base in this invocation.
There is no cache across processes.

`scene.glb` stores one primitive per distinct shape in metres, Y up.
The mesh file alone shows the geometry at the origin. `placements.kd`
contains the per-instance transforms and finishes. The viewer uses both
for its indirect draws and shadow pass. Run it with the
[integrated shader SDK](#build-the-compiler).

```sh
bin/kuda run dist/wide/scene.sel
```

Drag or use the arrow keys to orbit. Escape resets the view. The app
uses the inspection viewer’s browser device bridge. Check the new library
and the example without a GPU using these commands.

```sh
kuda run adapter/kuda/stdlib/testdata/scene
kuda run examples/kuda/turntable -- --self-test dist/turntable-check
```

This is in-memory composition with local references and per-field
overrides. It does not read or write OpenUSD files.

## Generate a part, inspect it and export it

Run these from the checkout root. Give each command a new directory.
The hub accepts whole micrometres. The grip samples a tapered, twisted
profile with two knurled bands. Stop each preview with Ctrl+C before
starting another on the same port.

```sh
bin/kuda run examples/kuda/turntable -- hub dist/my-hub --bore-um=24000 --grooves=3 --tolerance-um=4 --stl
bin/kuda run dist/my-hub/scene.sel
bin/kuda run examples/kuda/turntable -- grip dist/my-grip
bin/kuda run dist/my-grip/scene.sel
bin/kuda run examples/kuda/turntable -- grip dist/my-fine-grip --fine --stl
```

Each export reopens `scene.glb` and checks its position, normal, UV and
index records. Add `--stl` for a binary `scene.stl` with millimetre coordinates
and Z up. GLB uses metres and Y up. It repeats each triangle's corners to
preserve hard edges. The viewer applies a Selena satin steel shader.
Other viewers use the GLB's brass material.

| Hub option | Default | Range |
|---|---:|---|
| `--diameter-um` | 80000 | Even, 48000 to 240000 |
| `--bore-um` | 24000 | Even, 6000 to the outer diameter minus 32000 |
| `--height-um` | 36000 | 24000 to 120000 and at least 20000 + 4000 per groove |
| `--grooves` | 3 | 0 to 6 |
| `--tolerance-um` | 4 | 1 to 100, applied separately to the profile and revolution |

The command prints one JSON record. `vertices` counts welded vertices.
`glb_vertices` counts exported corners. The hub's profile fit and circular
chord bounds add conservatively. For an export, include the maximum
measured vertex displacement in `glb_rounding_um` or `stl_rounding_um`.
The grip has a sampling resolution and no analytic fit guarantee.
Check fits and downstream tolerances independently before fabrication.

To keep a part's properties with your simulation inputs, redirect stdout.
The center and inertia refer to the source mesh in millimetres with Z up,
even when you export only a Y-up GLB.

```sh
bin/kuda run examples/kuda/turntable -- hub dist/bearing --bore-um=26000 > bearing.json
```

The viewer accepts at most 524,288 imported vertices. Turntable includes
a preview project for at most 174,762 triangles. Larger parts report
`"preview":false` and keep their full export resolution. The fine grip
uses 1,536 points on each of 640 sections and exports 1,966,080 triangles.

### Use the geometry library

Import `std.selena` in an integrated Kuda project. Supply a closed section
without repeating its first point. Use the plan's counts to size the output
slices. Mesh functions return a layout with a zero `status` on success.

- [TurnBezier, TurnPlan and TurnMesh](../adapter/kuda/stdlib/shape.kd)
  fit cubic profiles and revolve an integer radius and height section
  around Z. A positive inner radius defines a through bore. See the
  [grooved hub](../examples/kuda/turntable/hub.kd).
- [LoftPlan and LoftMesh](../adapter/kuda/stdlib/loft.kd) join corresponding
  XY points at increasing Z stations. Each ring must wind once around the
  axis and keep strictly increasing or decreasing angular order. The checks
  reject folds. The [grip](../examples/kuda/turntable/grip.kd) shows how
  to place more stations near small features.
- [SolidProperties](../adapter/kuda/stdlib/mass.kd) integrates a closed,
  outward-oriented triangle mesh with uniform density. Use just the populated
  millimetre coordinates and indices. The result describes the faceted mesh
  in its original Z-up frame. It reports surface area, volume, centroid and
  centroidal inertia in xx, yy, zz, xy, xz, yz order. The last three entries
  are signed tensor entries. Multiply volume in mm³ and inertia in mm⁵ by
  density in kg/mm³ to obtain kg and kg·mm². The balance checks can catch
  missing faces but cannot establish manifold topology or rule out
  self-intersections.

### Shape a surface in Selena

Inside a material, combine signed distances in the same coordinate frame.
This cuts a round bore through a rounded box. Negative values are inside.
A zero blend width keeps a sharp intersection.

```selena
let body = sdBox(p, vec3(0.45, 0.18, 0.32), 0.025)
let hole = sdCylinder(p, 0.09, 0.23)
let d = sdSubtract(body, hole, 0.0)
```

Use `sdRect`, `sdCircle` and `sdSegment` for profiles. Use `sdRevolve`
to map a 3D point to a 2D radial section or `sdExtrude` to give a profile
depth. Other built-ins include `sdSphere`, `sdCapsule`, `sdTorus`, `sdShell`,
`sdUnion`, `sdIntersection` and `bezier3`. See the [distant runners](../examples/kuda/procession/distance.sel).
Shader distances affect rendering. Exportable surfaces need explicit mesh
geometry from the Kuda side.

### Move a point and its normal together

The following fragment uses an ellipsoidal displacement. `p` and `n` are
the position and normal before the edit. The fourth field component is
the influence and the first three are its spatial gradient.

```selena
let w = fieldWeight(p - vec3(0.0, 0.1, 0.0), vec3(0.25, 0.1, 0.5))
let delta = vec3(0.0, 0.025, 0.0)
let moved = p + delta * w.w
let normal = deformNormal(n, delta * w.x, delta * w.y, delta * w.z)
```

For overlapping fields, sum the displacements and their three derivatives
at the original point. Call `deformNormal` once with those derivatives.
It applies the cofactor of the position Jacobian. Keep the magnitude of
each gradient until after combining the fields.

| Selena function | Result |
|---|---|
| `fieldSphere(p, radius)`, `fieldCapsule(p, a, b, radius)` | Signed distance and gradient as a `vec4` |
| `fieldUnion(a, b, width)` | Smooth minimum of two such fields, or the nearer field at zero width |
| `fieldWeight(offset, radii)` | Compact influence with continuous first and second derivatives |
| `fieldFiber(p, base, tip, radius)` | Radial influence along a segment, zero at the base and one at the tip |
| `fresnelSchlick(incident, transmitted, cosine)` | Reflectance from two indices of refraction and the view to half-vector cosine |
| `ggxDielectric(nh, nl, nv, fresnel, slope)` | GGX reflection with correlated Smith visibility. Square perceptual roughness for slope and multiply the result by the positive light cosine. |
| `transmittance(absorption, distance)` | Beer-Lambert transmission for three nonnegative absorption coefficients |
| `diffusionTail(radius, distanceRGB)` | Fraction of a normalized two-exponential diffusion profile outside a radius, per channel. Use positive distances in the same units as the radius. |
| `diffuseWrap(cosine, wrap)` | Diffuse response with a separate wrap amount for each RGB channel |

For a ring between radii `a` and `b`, use
`diffusionTail(a, d) - diffusionTail(b, d)` as the RGB weight.
Return the unmeasured tail to the center sample to keep uniform lighting
constant. The profile follows [Christensen and Burley's approximation](https://www.seanet.com/~myandper/abstract/memo1504.htm).

The compiler emits only the helpers a shader uses. See the [numeric GPU
probes](../adapter/kuda/testdata/fields/sample.sel) for boundary cases.
For mesh operations, add the [geometry package](../adapter/kuda/geometry)
as a local Kuda dependency as in [the example](../examples/kuda/portrait/kuda.toml).
It has double-precision field functions, `RayTriangle`, `FitPins`,
`Pinned` and `PinnedNormal`. `CatmullClark` refines rectangular quad grids
with open edges or a wrapped row. `CurveAt`, `StrandOffset`, `TaperWidth`
and `RibbonAt` construct a strip along a guide.

### Compile a Selena pass inside a Kuda program

Import the local `selena_compiler` package from
[`adapter/kuda/compiler`](../adapter/kuda/compiler/main.kd). Call
`CompileStage(source, directory)` on a single shader of at most 1 MiB.
Create the directory first and check the boolean result. The function
rejects existing stage outputs. The [example](../examples/kuda/portrait/stage.kd)
writes one directory per pass. To run the checks from the checkout, use

```sh
kuda test adapter/kuda/geometry
kuda test examples/kuda/portrait
kuda test adapter/kuda/testdata/fields/check
```

## Animate a crowd on the GPU

```sh
bin/kuda check examples/kuda/procession/scene.sel
bin/kuda run examples/kuda/procession/scene.sel
```

[Procession](../examples/kuda/procession/scene.sel) updates 65,536 runners at
a fixed 60 Hz simulation step. The clock advances at most four steps per
display frame. Drag to change the camera and use **Reset view** to return to
the automatic orbit.

1. [Routes](../examples/kuda/procession/routes.sel) writes an immutable
   position for each runner and step. Each counterflow lane has a cyclic
   row offset. [Flow](../examples/kuda/procession/flow.sel) inverts that
   offset to find at most eight neighbors in a three-by-three region.
   Each runner yields, sidesteps and advances its gait. The limited lane
   width and speed bounds make that search sufficient for this track.
   The model does not resolve arbitrary rigid-body collisions.
2. The kernels keep positions on a 1/16,384 m grid and gait phase in
   1/1,048,576 cycles. This keeps an interaction decision independent of
   floating-point contraction. The renderer still uses floating-point
   transforms. A runner keeps its own history even outside the camera.
3. [Visibility](../examples/kuda/procession/cull.sel) builds a stable
   order and three draws without a CPU visibility readback. Nearby runners
   within 28 m of the camera in the ground plane get up to 512 rig slots.
   [Skinning](../examples/kuda/procession/skin.sel) blends procedural idle,
   walk and run motion, solves both knees and composes 13 joint transforms.
   It deforms the 320-triangle [rest pose](../examples/kuda/procession/figure.kd)
   once for the runner and shadow passes. More distant runners and overflow
   use animated, depth-tested silhouettes.
4. [The audit pass](../examples/kuda/procession/audit.sel) returns a
   64-byte diagnostic record. It includes directed contacts, pose counts
   and samples from the joint palette. A pair can count in both directions.
   Feedback never drives the simulation clock.

Use `import source "figure.kd"` in a stream's `main.kd` for a helper in the
same package. The compiler stages up to 32 explicitly named sibling source
files. Keep shader imports in `main.kd`. A procedural vertex stream can
request an opaque depth write with `render { blend opaque depth write }`
and a corresponding `depth(...)` attachment. This keeps distant figures
in the correct order even when the compacted order differs from depth.

To compare against a run with neighbor interaction disabled, run from the
checkout with the native replay tools available. Use fresh output paths.

```sh
export SELENA="$PWD/bin/selena"
kuda run adapter/kuda/native/replay -- examples/kuda/procession dist/runners
mkdir dist/solo-trace
kuda run adapter/kuda/native/crowdcheck -- dist/runners --no-interaction dist/solo-trace
kuda run adapter/kuda/native/replay -- --trace dist/solo-trace dist/solo
kuda run adapter/kuda/native/crowdcheck -- dist/runners dist/solo
```

On WSL, add `--windows` after `--` on both replay commands for the Windows
Vulkan driver. The checker compares the inputs, pipeline table and frame
bytes, allowing only the control bit and its checksum to change. It checks
every draw range, requires zero contacts in the control and verifies that
joint samples, gait phases and clip populations change.

## Compile a render graph

From the Selena checkout with the [integrated SDK](#build-the-compiler),
check the whole airship scene, open its preview or build a web bundle.

```sh
bin/kuda check examples/kuda/meridian/scene.sel
bin/kuda run examples/kuda/meridian/scene.sel
bin/kuda build examples/kuda/meridian/scene.sel -o dist/ship
```

Use `bin/kuda run examples/kuda/meridian/scene.sel -- check` for a one-shot
HTTP check. To record native frames, build the same project with
`bin/kuda selena --stream --native examples/kuda/meridian dist/recorder`.
The [native replay guide](../adapter/kuda/native/README.md) explains the
input packets and Vulkan player.

Put `scene.sel` beside `main.kd`. The [Solstice producer](../examples/kuda/solstice/main.kd)
imports `shadow.sel` as `shadow` and `observatory.sel` as `dial`.
Its [graph](../examples/kuda/solstice/scene.sel) connects the two.

```selena
@budget(vram = 20MiB, commands = 1024)
graph Solstice(size: uvec2) {
    uniform light: shadow
    uniform camera: dial

    resource atlas: textureDepth2d(1024, 1024)
    resource depth: textureDepth2d(size)

    pass sun = render shadow(light) -> depth(atlas)
    pass view = render dial(camera, atlas: atlas) -> color(swapchain), depth(depth)
        clear(0.008, 0.026, 0.071, 1.0)
}
```

The compiler orders passes by their inputs and keeps presentation last.
Here `view` samples the depth texture written by `sun`. Both passes run
on every frame because the sun moves. For fixed lighting, see
[Meridian](../examples/kuda/meridian/scene.sel). Its `once` passes select
shadow casters, draw the shadow map and light the sky on frame zero.
Both textures stay live across frames.

- Declare each uniform block, buffer and texture before using it. The first
  argument of each shader names its uniform block. A shader can read a
  prefix of another shader’s block when field names, types, array lengths
  and byte offsets agree. Named inputs connect render shaders to textures
  and compute kernels to buffers or depth textures. A `post` pass uses `selScene` for its
  scene color.
- Use `color(a, b)` for two outputs in location order. Each target has one
  clear writer. Later passes may use `load(a)` to draw over its contents
  in declaration order. A texture reader sees the final layer.
  The optional `clear(r, g, b, a)` applies to all color attachments.
  Color defaults to opaque black and depth to 1.
- Use `texture2d(rgba16float, size)` or `textureDepth2d(size)` for
  square targets that follow the surface. Fixed widths and heights can
  differ. Dimensions range from 1 to 2,048 pixels. External textures
  come from the producer, for example
  `external paint: texture2d(rgba8unorm_srgb) repeat`. Color samplers
  clamp by default. The producer supplies the declared format.
- Passes using the same stage of an imported shader share one pipeline
  with separate bind groups. Two temporary targets can share an allocation
  if their formats and extents match and their lifetimes do not overlap. See the
  [four-pass reuse test](../adapter/kuda/testdata/graph/scene.sel).

### Read the budget

`check` prints the order, first-frame and later command counts in bytes,
and the target and buffer allocations at `maxSide` (default 2,048). The optional
`vram` limit covers physical offscreen textures and declared `upload`,
`history` and `storage` buffers. It excludes the swapchain, external assets, uniform
blocks and driver overhead. The optional
`commands` limit counts KGPU command records in bytes. The compiler
rejects a graph that already exceeds the limit. The generated frame
function checks it again with the application's upload counts. The
96-byte header and bulk data occupy separate space.

Meridian has two schedules. Frame zero adds two texture uploads, one
mesh and seven buffer writes. Later frames add two writes carrying 80
bytes of camera data.

| Occluders | Passes on first / later frames | Command bytes before uploads | Command bytes with uploads | Total bytes per later frame |
|---|---:|---:|---:|---:|
| 1 to 3 | 9 / 6 | 2,712 / 840 | 3,296 / 888 | 1,232 |
| 0 | 7 / 4 | 2,440 / 568 | 3,024 / 616 | 928 |

The total includes the header, alignment and attachment data. Both
schedules allocate the same resources at startup. At 2,048 pixels per
side, four physical targets and eleven buffers use 57,499,308 bytes of
the 64 MiB budget.

### Use the generated Kuda functions

1. Call `BeginMeridian(out, tick, side, uploads, occluders)` with a `gpu.RenderBudget`
   containing just the application's `writes`, `meshes` and `textures`.
2. Call `AllocateMeridian(&mut slots)` with the same starting cursor on
   every frame. On frame zero, upload the external textures, pass their
   views in `MeridianInputs` to `CreateMeridian`, then upload the mesh,
   poses, bounding sphere, detail thresholds and index counts. Upload
   one zero to the fallback buffer `noDepth`.
3. Pack and write the uniforms that changed. Call
   `DrawMeridian(out, &scene, tick, mesh, side, occluders)` to run the
   schedule and submit the frame. A zero result signals failure. Start
   again at frame zero with fresh resources after a resize.

The compiler omits the input argument for graphs without external
textures and the mesh argument for graphs without indexed draws. Only
graphs that use `tiles(n)` take a `side` argument on `Draw`. Use the same
side as `Begin` and `Create`. Graphs using `when(name)` take one final
`u32` count on both `Begin` and `Draw`. Pass the same count to both calls
within a frame.
A graph supports up to 64 passes, 63 textures and 64 buffers. Combine
compute, opaque render and post passes with up to four color attachments
per render pass, one shared indexed mesh and
[indirect draws](#batch-materials-and-light-them-in-a-later-pass).
Use a [stream producer](#build-a-multi-pass-project) for feedback,
blending or other vertex layouts.

## Compile directly to a shader stage

With the integrated CLI, choose a language and a stage. The default is
the render stage. A request for a missing stage fails.

```sh
bin/kuda selena --wgsl examples/kuda/meridian/hull.sel
bin/kuda selena --metal --compute examples/kuda/cull.sel
bin/kuda selena --wgsl --compute examples/kuda/meridian/meshlets.sel
```

The last file contains only a `compute` block. A standalone compute
shader declares its own bindings and can omit the uniform buffer.
In a render graph, a compute pass uses a single kernel and its slot-zero
uniform must match a prefix of the selected graph uniform. The fleet
binds the same camera block to the ship and meshlet classifiers.

These commands use Kuda's direct native backend. With stock Kuda you
can run the same compiler from source or build it once for reuse.

```sh
kuda run --target=native adapter/kuda/compiler/native -- --check examples/kuda/meridian/hull.sel
kuda build --target=native -o bin/shadernative adapter/kuda/compiler/native
bin/shadernative --metal examples/kuda/meridian/hull.sel
```

The [native entry point](../adapter/kuda/compiler/native/main.kd) reads
up to 1 MiB of shader source per invocation. It also accepts `--gltf`.
Stream builds use that entry point for shader translation and model import,
then target WebAssembly or native machine code for the frame producer.

The self-hosted Kuda 0.18 compiler can also build the full driver.
Embed the KGPU budget source so the driver can include it when assembling
a project. These commands work from the Selena checkout.

```sh
kuda build --embed budget.kd=adapter/kuda/compiler/kgpu/budget.kd \
  -o bin/selena-native adapter/kuda/compiler
bin/selena-native --self-test
bin/selena-native --check examples/kuda/visage/portrait.sel
bin/selena-native examples/kuda/visage/portrait.sel dist/portrait-pass
```

The integrated CLI for packaging WebAssembly uses the pinned Go bootstrap.
The browser uses a JavaScript WebGPU bridge and Vulkan replay uses a C binding.

## Compile with stock Kuda

From this repository with Kuda 0.13, run

```sh
kuda run serve.kd -- opal
```

Open [Opal](http://127.0.0.1:8000/) in a WebGPU browser. Move the light
or press **Play**. The [Kuda mesh producer](../examples/kuda/opal/main.kd)
builds an indexed sphere with 3,968 triangles. The browser uploads the
mesh once, then writes only 16 bytes of light data per frame. The
[shader](../examples/kuda/opal.sel) uses `thinFilm(cosTheta, thicknessNm, ior)`
to compute RGB reflectance for a dielectric film. The function takes a
viewing cosine, thickness in nanometers and the film's refractive index.

To compile a shader without the preview, choose a fresh output directory.

```sh
kuda run adapter/kuda/compiler -- --check examples/kuda/opal.sel
kuda run adapter/kuda/compiler -- examples/kuda/opal.sel dist/opal
kuda run adapter/kuda/compiler -- --web examples/kuda/opal.sel dist/opal-web
```

The default package includes private Kuda runtime helpers and has no
JavaScript dependency. `--web` adds browser modules and a freestanding
`selena.wasm`. `--scene` builds the [ScenePaint profile](#render-through-stdscene3d)
and uses the stock runtime's `x.scene3d` import in the generated producer.
The integrated build uses `std.scene3d` and `std.selena` directly.

Run the numeric film tests and the standalone package checks with

```sh
kuda run adapter/kuda/testdata/lighting
kuda run adapter/kuda/testdata/portable/check.kd -- --validate
```

The second command needs Naga and SPIR-V Tools on PATH. It checks every
conformance source, validates each generated stage with Naga and
`spirv-val`, then builds the generated Kuda packages for WASM.

## Package Selena as a native command

Run these commands from the checkout with a fresh output path.

```sh
kuda run adapter/kuda/standalone/main.kd -- bin/selena
kuda run adapter/kuda/standalone/check.kd -- bin/selena
bin/selena --material Base testdata/conformance/extends.sel dist/base
bin/selena --web examples/kuda/tideglass/step.sel dist/waves
bin/selena --stream examples/kuda/tideglass dist/tideglass
```

The executable carries the Kuda support files and the optional browser
runtime. Checking one shader or emitting its native package needs no checkout,
Go installation, JavaScript engine or external compiler. Graph checks
invoke Kuda to type-check the generated producer. `--web`,
`--stream`, `--wasm` and `--scene` invoke Kuda for WASM. Use `KUDA` to select a
compiler. `KUDA_CC` selects a backend for the host build driver. The GPU
recorder and shader translator use `--target=native` independently.

Graph builds need `api --source` and `build --gpu-runtime` to load the
stock writer and player. If your self-hosted CLI lacks these flags, you
can select the stage-0 companion for the standalone command.

```sh
KUDA=kuda-stage0 bin/selena examples/kuda/meridian/scene.sel dist/ship
```

A file may define several materials. The compiler selects the last one by
default. Use `--material NAME` to select another one. A derived mesh with
an implicit vertex stage can call `super.surface(geo)`. Inherited
parameters keep their offsets. See [Base and Tinted](../testdata/conformance/extends.sel).

## Render water with feedback and post-processing

```sh
kuda run serve.kd -- tide
```

Open [Tideglass](http://127.0.0.1:8000/) and drag on the water.
Use `kuda run serve.kd -- tide check` for a one-shot HTTP check.
The [Kuda frame producer](../examples/kuda/tideglass/main.kd) records
resource creation, bindings, brush updates, the texture copy and both
render passes in one KGPU stream. The browser sends the canvas size and
pointer coordinates to WASM and replays the stream on WebGPU. The first
frame includes the shaders and uniform defaults. Subsequent frames reuse
the resources and upload only a 16-byte brush. The water stays on the GPU.

1. [Ripple](../examples/kuda/tideglass/step.sel) reads a cell and its four
   neighbors with `state(dx, dy)`. Signed offsets clamp at the grid edges.
   `cell.uv` is the normalized center of the cell.
2. The GPU copies the new state into a 256 × 256 `rgba32float` texture.
   [Tideglass](../examples/kuda/tideglass/water.sel) reconstructs the water
   surface from integer texel reads, then writes radiance and highlights
   to two `rgba16float` attachments.
3. [Develop](../examples/kuda/tideglass/finish.sel) reads the scene with
   `sceneColor(post.uv)` and scales its bloom taps with `sceneSize()`.
   Bind the scene as `selScene` and its sampler as `sam_selScene`. For
   explicit mip levels use `sceneColorLevel(uv, lod)`.

### Import typed shaders

```kuda
import shader "shadow.sel" as shadow
import shader "hull.sel" as hull
```

Place these declarations after the package name in `main.kd`. The
[airship](../examples/kuda/meridian/main.kd) uses six such imports.
Check all the modules together or build a web project.

```sh
bin/kuda check examples/kuda/meridian/scene.sel
bin/kuda build examples/kuda/meridian/scene.sel -o dist/ship
```

The Selena stream compiler resolves each declaration to a Kuda package
and runs Kuda's type checker. The stream compiler assigns descriptor IDs
in import order and generates `gpu_plan` and `gpu_format`. A graph infers
each target format. For projects without a graph, use
`bin/kuda selena --stream --check PROJECT` and add `target rgba16float`
after an alias for floating-point offscreen color. Stock `kuda check` and
`kuda fmt` do not parse `import shader` in a bare Kuda file.

```kuda
var view = hull.Defaults()
view.eye = [0.0f32, 0.0f32, 4.0f32, 1.0f32]
var block: hull.UniformBlock
if !hull.PackEye(block.bytes[..], &view) { return false; }
gpu.GpuOpWriteBuffer(out, camera.handle, hull.EyeOffset as u32,
    block.bytes[0..hull.EyeBytes].as_bytes())
```

- `hull.Uniforms` stores compact column-major components. `hull.Pack`
  writes the shader layout including alignment gaps, 16-byte array
  strides and padded matrix columns. The per-field packers write just
  that field at the start of the supplied slice. The generated packers
  check capacity and finite values before writing.
- Use `@range(0, 1, 0.01) param gain: float = 0.75` to constrain a
  scalar. `Validate`, `Pack` and `PackGain` enforce the inclusive bounds.
  Defaults must fit the range. The optional positive step is a UI hint.
  The generated constants are `GainMin`, `GainMax` and `GainStep`.
- `hull.Allocate(&mut slots)` reserves a shader, pipeline and default
  bind group. Pass that pipeline and a `hull.BindGroup` to `hull.Create`
  during setup. Use `gpu.GpuUseProgram(out, pipe.handle)` during a pass.
  A `textureDepth2d` requires `gpu.DepthView`. Passing a `gpu.ColorView`
  fails type checking. Resource lifetimes, handle validity, offsets and
  buffer sizes still require runtime checks.
- `hull.Plan()`, `hull.WGSL()` and `hull.MSL()` expose the embedded assets.
  Shaders with both stages also expose `ComputePipeline`, `ComputeBindGroup`,
  `AllocateCompute`, `CreateCompute`, `ComputeWGSL` and `ComputeMSL`.
- A regular `bin/kuda selena input.sel out` build emits a separate
  `out/bindings` package for the integrated SDK. Its exported names use
  the material name, such as `MeridianUniforms` and `PackMeridianEye`.

### Build a multi-pass project

```sh
bin/kuda selena --stream examples/kuda/tideglass dist/water
```

Give `--stream` a project directory and a fresh output directory. The project
contains a WASM `kuda.toml`, a `main.kd` that imports `std.scene3d as gpu`,
`app.mjs`, `index.html` and 1 to 64 `.sel` files. Both single and grouped
Kuda imports work. Use letters, digits, underscores and hyphens for
shader names. The compiler discovers dependencies from shader imports or
from embedded plan paths. Choose one style per project. Unreferenced
files do not enter the build. Each referenced `.sel` file gives the
producer a directory of build inputs. For example, `step.sel` supplies
`@embed_bytes("step/compute.wgsl")`, `step/plan.json`, `step/defaults.bin`
and `step/scene.digest`. Render stages supply `render.wgsl`. The plan omits
the shader text because Kuda sends the WGSL in the first frame. Pass
`@embed_bytes("stream.digest")` to `GpuBeginFrameV2` to identify the
whole set of compiled shaders. The digest covers names and plans in
filename order. Graph projects also include the shader import declarations
in source order and the graph source. Packed model bytes come last.

For embedded plans, export these functions from the producer for
[`createStream`](../adapter/kuda/device.mjs).

| WASM export | Contract |
|---|---|
| `gpu_plan(id)` | Return the embedded plan bytes. Use consecutive IDs from 1 through 64 and an empty slice after the last ID. Each compute descriptor selects one kernel. |
| `gpu_format(id)` | Return a KGPU color format ID for the render targets. Zero selects the canvas format and 3 selects `rgba16float`. |
| `scene_frame(state, input, out)` | Write a KGPU v2 frame and return its length. The host supplies 32 persistent state bytes, up to 32 input bytes and an output buffer sized by the compiler. Return zero to reject the input. |

Use `gpu.RenderCommands(budget)` for the command bytes of a surface
frame recorded with the render helpers. Provide resource counts, uniform
writes, fullscreen passes and single-draw indexed passes in a
`gpu.RenderBudget`. Mesh and texture uploads include their staging writes.
The writer rejects a frame if its recorded size disagrees with the
reserved command area.

Kuda also generates `gpu_frame_capacity()`. It starts with 64 KiB and
adds the packed model size, any embedded `levels.bin` and 512 bytes for
each material range.
Graph projects add their first-frame header, aligned command region,
shader code, bind groups and attachments. Both the recorder and browser
reserve that space once. Frame capacity cannot exceed 64 MiB.

The output directory contains `producer.wasm`, `app.mjs`, `device.mjs`,
`kgpu.mjs` and `index.html`. Serve these together. For older single-shader
clients, import `createDevicePipeline` from `selena.mjs`. The shared
`device.mjs` now contains only the descriptor helpers and stream host.

Stock Kuda extends a private copy of the SDK writer and player during
the build. The integrated CLI already provides both extensions.

## Import a static glTF model

```sh
bin/kuda selena --gltf examples/kuda/meridian/scene.gltf airship.ksm
bin/kuda selena --stream examples/kuda/meridian dist/airship
```

The first command packs untextured models as KSM1 and textured models
as KSM2. The second command does
this automatically. Put either `scene.gltf` with one sibling buffer or
`scene.glb` with one embedded buffer beside `main.kd`. The producer can
then use `@embed_bytes("scene.ksm")`. No model parser ships in the app.

The importer selects the default glTF 2.0 scene, bakes node transforms,
corrects mirrored winding and flattens indexed triangles. It keeps the
first UV set and transforms normals by the inverse transpose. Missing
normals produce flat shading. Each primitive keeps its linear base color,
metallic, roughness and emissive factors. The supported profile is opaque
and single-sided. Skins, animation, morph targets and glTF extensions
are unsupported.

For textures, supply a sibling PNG or an embedded image buffer view.
Use non-interlaced RGB8 or RGBA8, `TEXCOORD_0`, repeat wrapping and
linear filtering without mipmaps. The importer decodes each referenced
image once. Base color uses hardware sRGB decoding. Metallic and roughness
use the linear blue and green channels. Other texture slots are unsupported.

The model and its buffer together may occupy up to 36 MiB. The importer
allows 4,096 node indices, 1,024 parts and up to 16 MiB each for vertices
and indices. Each PNG may occupy 18 MiB with at most 16 MiB of decoded
pixels including row padding. Each dimension must be 1 to 8,192 pixels.
KSM2 files may occupy up to 48 MiB.

Use `import std.scene3d as gpu`. See the [Meridian producer](../examples/kuda/meridian/main.kd)
for the full command sequence.

| Operation | Result |
|---|---|
| `gpu.ReadMesh(data)` | Read counts, center and radius in constant time. Zero parts signals an invalid header. |
| `gpu.ReadMeshPart(data, i)` | Read the index range and PBR factors. Zero indices signals an invalid part. |
| `gpu.ValidateMesh(data)` | Check range coverage, finite vertices, normals and indices. |
| `gpu.GpuUploadMesh(out, vertices, indices, data)` | Validate and upload both buffers once. Reserve 96 command bytes and the aligned buffer payloads. |
| `gpu.ReadMeshLOD(data, extra, levels)` | Return the mesh with its combined index count. Zero parts signals an invalid header or count table. |
| `gpu.MeshLODCount(data, extra, levels, i)` | Read one level's index count. Level zero uses the full mesh. An invalid level or header returns zero. |
| `gpu.GpuUploadMeshLOD(out, vertices, indices, data, extra, levels, scratch)` | Upload the original vertices and all index ranges for 96 command bytes. Provide four scratch bytes per combined index. |
| `gpu.ReadMeshTexture(data, part.baseTexture)` | Read the width, height, 256-byte aligned row pitch and pixel offset. Width zero means missing or malformed. |
| `gpu.GpuUploadMeshTexture(out, staging, texture, view, data, offset, srgb)` | Upload one map. Choose `true` for paint and `false` for metallic and roughness. Reserve 160 command bytes and the padded pixels. |
| `gpu.WriteMeshBatch(dst, data)` | Pack three `vec4` rows per part. Each slot must reference one shared image or be absent. Zero parts indicates an incompatible batch. |
| `gpu.GpuUploadIndexed16(out, vertices, indices, points, order)` | Upload procedural 32-byte vertices and little-endian 16-bit triangle indices. Use up to 65,536 vertices and a multiple of six indices for four-byte alignment. |
| `gpu.GpuBindMesh(out, vertices, indices, mesh)` | Bind both buffers. Set `mesh.index16` for procedural 16-bit indices. KSM uses 32-bit indices. Reserve 48 command bytes per pass. |
| `gpu.GpuDrawMeshPart(out, part)` | Draw one range. Reserve 32 command bytes. |

KSM2 keeps the KSM1 header and 64-byte material rows. Each row stores
absolute image offsets at bytes 8 and 12 and the first vertex and vertex
count at bytes 40 and 44. Zero image offsets select the material factors
alone. Each part owns a contiguous vertex span. This lets the vertex
shader use `vertexIndex` to look up a material without an extra attribute.
After the indices, each unique image has four little-endian `u32` values
(width, height, pitch and zero) followed by the padded RGBA8 pixels.

`gpu.PerspectiveMatrix` and `gpu.OrthographicMatrix` fill 16-element
`f32` slices such as `view.mvp[..]`. The byte-oriented functions
`gpu.Perspective(dst, eye, target, fovY, aspect, near, far)` and
`gpu.Orthographic(dst, eye, target, width, height, near, far)` write
a column-major view-projection matrix into 64 bytes. Use three-element
`f32` slices for eye and target, Y up, vertical field of view in radians
and a depth range of [0, 1]. Invalid inputs leave the destination intact.

## Light a material with a scene camera

```selena
material Brass {
    param eye : vec4
    surface(geo) -> color {
        let v = normalize(eye.xyz - geo.worldPos)
        let s = withNormal(pbr(vec3(1.0,0.61,0.18),0.24,0.93),geo.worldNormal)
        let sun = directPBR(s,v,vec3(0.48,0.80,0.36)) * vec3(3.9,3.25,2.55)
        let env = environmentPBR(s,v,vec3(0.32),vec3(0.23,0.54,0.88))
        return displayRGB(sun + env)
    }
}
```

`directPBR` takes directions from the surface to the camera and light.
It returns the linear diffuse and GGX specular response including the
light cosine. Multiply by the light color, intensity and visibility.
`environmentPBR` takes diffuse irradiance divided by π and prefiltered
reflection radiance. It applies occlusion and adds emission, so call it
once per surface. `displayRGB` tone maps the sum and encodes sRGB.
The [airship shader](../examples/kuda/meridian/hull.sel) uses
`sampleEnvironment(map, direction, roughness)` for reflections and
`sampleIrradiance(map, normal)` for diffuse light. Both take a filterable
2D map and a `vec3` direction. Bind a linear repeat sampler. Stack six
equal equirectangular images vertically, with +Y at the top. The first
five cover roughness 0, 0.25, 0.5, 0.75 and 1. The sixth stores diffuse
irradiance divided by π. The [sky baker](../examples/kuda/meridian/environment.sel)
renders this map once using 48 samples per texel in a 256 × 768 HDR target.

### Feedback bindings

A `kind feedback` package emits a single 20-byte dispatch record and no
draw. Set width and height to positive cell counts and layers to one.
Each workgroup covers 8 × 8 cells. Bind group zero as follows.

| Binding | Name | Resource |
|---|---|---|
| 0 | `uniforms` | Material defaults and parameter updates |
| 1 | `grid` | Four unsigned 32-bit words holding width, height, cell capacity and zero |
| 2 | `src` | Read-only storage with one `vec4` per cell |
| 3 | `dst` | Separate writable storage with one `vec4` per cell |

Set capacity to the smaller buffer's cell count. Swap the buffers after
each dispatch. A grid larger than the declared capacity produces no writes.
The [numeric probe](../adapter/kuda/testdata/ripple/main.kd) supplies
an independent Kuda implementation of the drop, wave and normal passes.

## Multiple render targets

Mesh and screen shaders can return up to four named color outputs and an
optional depth value. Pass a `formats` array indexed by fragment location
to `createDevicePipeline`. Leave gaps in the target list as `null`. A
depth-only shader uses an empty color list. Supply attachments with matching
formats when recording. See [two outputs](../testdata/conformance/fragment-two.sel)
and [explicit locations](../testdata/conformance/fragment-four.sel).

A three-component output uses `rg11b10ufloat` and requires the
`rg11b10ufloat-renderable` device feature. Use an explicit `vec4` output
for an RGBA attachment on adapters without it. Call `requiredFeatures(...plans)`
when requesting a device for multiple pipelines.

## Filter a shadow map

In a Selena material, declare a depth texture and compare the receiver
depth with nearby texels.

```selena
material ShadowReceiver {
    param lightSpace : mat4
    param atlas : textureDepth2d
    surface(geo) -> color {
        let clip = lightSpace * vec4f(geo.worldPos, 1.0)
        let ndc = clip.xyz / clip.w
        let uv = ndc.xy * vec2(0.5, -0.5) + vec2(0.5)
        let lit = sampleShadow(atlas, uv, ndc.z - 0.00036)
        return vec3(0.15 + 0.85 * lit)
    }
}
```

`sampleShadow(map, uv, depth)` returns the fraction of a 3 × 3 neighborhood
that sees the light. It uses the actual dimensions of mip level zero,
clamps taps to the edge and returns 1 outside the unit square or depth
range [0, 1]. The caller supplies any depth bias. With a
`textureDepth2dArray`, pass an `i32` layer as the fourth argument. The
compiler clamps the layer to the available range. Neither form needs a
sampler binding. Use `sampleDepth` for a single raw depth.

For a finite light, use
`sampleSoftShadow(atlas, uv, depth, width, slope)` on a 2D depth texture.
The function uses [percentage-closer soft shadows](https://developer.download.nvidia.com/shaderlibrary/docs/shadow_PCSS.pdf).
Twelve depth taps estimate blocker separation. Sixteen rotated taps
filter visibility over a disk that grows with that separation. Width
is the disk radius in normalized UV per unit of depth separation.
A nonpositive width selects one comparison. UV or depth outside the
unit interval returns full visibility. Pass receiver depth with any
desired bias already subtracted.

The optional `vec2` slope gives the change of depth per unit of U and V.
Compute the receiver plane before conditional shading to keep derivatives
in uniform control flow. Here `clip` is the orthographic position in
light space after deformation.

```selena
let uv = clip.xy * vec2(0.5, -0.5) + vec2(0.5)
let point = vec3(uv, clip.z)
let plane = cross(dpdx(point), dpdy(point))
let slope = -plane.xy * sign(plane.z) / max(abs(plane.z), 0.000000001)
let visibility = sampleSoftShadow(atlas, uv, clip.z - 0.0002, 0.167, slope)
```

This approximation uses one depth per texel. Very thin geometry and
steep receiver angles can still alias. The portrait bounds the gradient
near silhouettes. See [the render graph](../examples/kuda/visage/scene.sel).

[Solstice](../examples/kuda/solstice/main.kd) uploads a 1,180-vertex mesh
and 4,542 indices once. A [light pass](../examples/kuda/solstice/shadow.sel)
draws it into a 1,024 × 1,024 `depth32float` map. The
[perspective pass](../examples/kuda/solstice/observatory.sel) binds the
map as input and uses a separate depth buffer for visibility. Each
subsequent frame uploads 112 bytes for the sun and 208 for the camera
and material. See [native replay](../adapter/kuda/native/README.md) for
the matching Vulkan format and the Windows and Linux checks.

## Batch materials and light them in a later pass

Check [Lantern’s graph](../examples/kuda/lantern/scene.sel), build a web
bundle in a fresh directory or start the WebGPU preview. Drag on the dial
to move the light.

```sh
bin/kuda check examples/kuda/lantern/scene.sel
bin/kuda build examples/kuda/lantern/scene.sel -o dist/lantern-web
bin/kuda run examples/kuda/lantern/scene.sel
```

The graph lists the final lighting pass first. Kuda follows buffer and
texture dependencies to schedule the four passes in one submission.

```selena
@budget(vram = 97MiB, commands = 1536)
graph Lantern(size: uvec2) {
    uniform light: projection
    uniform brass: geometry
    uniform ceramic: geometry
    buffer orbits: upload(vec4, 64)
    buffer poses: storage(vec4, 128)
    buffer draws: storage(u32, 8)
    resource mask: texture2d(rgba16float, size)
    resource albedo: texture2d(rgba16float, size)
    resource relief: texture2d(rgba16float, size)

    pass shade = render lighting(light, mask: mask, albedo: albedo, relief: relief)
        -> color(swapchain)
    pass shadows = render projection(light) indirect(poses, draws, 2)
        -> color(mask) clear(0, 0, 0, 0)
    pass surfaces = render geometry(brass, ceramic) indirect(poses, draws, 2)
        -> color(albedo, relief) clear(0, 0, 0, 0)
    pass cull = compute geometry.classify(frame: light, orbits: orbits,
        instances: poses, args: draws) dispatch(1, 1, 1)
}
```

1. [Classify](../examples/kuda/lantern/geometry.sel) keeps spheres that
   touch the canvas or cast a visible shadow. A 64-lane prefix scan
   computes stable ranks for brass and ceramic separately. Each half
   of a 32-bit counter can hold the entire workgroup.
2. [Project shadows](../examples/kuda/lantern/shadow.sel) uses the
   GPU-written counts at indirect offsets 0 and 16. The vertex shader
   projects each sphere along the light direction onto the plate.
3. The geometry pass reuses both draws. Each batch binds its own material
   and 1,024-byte region of the instance buffer. The two attachments
   store base color with metalness and signed normals with edge coverage.
4. [Resolve lighting](../examples/kuda/lantern/lighting.sel) filters
   the shadow mask and shades the orbs and plate in a fullscreen pass.

These are projected shadows on a plane. The demo has no general shadow
map or depth test. Keep the non-overlapping orbit layout when changing
radii or adding batches.

### Connect compute to indirect draws

- `compute geometry.classify` selects the single kernel in the imported
  `geometry` shader, which also defines the material for `surfaces`.
  `dispatch(1, 1, 1)` launches one workgroup. Each dimension accepts
  1 to 65,535 workgroups. On the X and Y axes, `tiles(n)` rounds the
  surface side divided by `n` up to a whole number of workgroups.
  Tile sizes range from 1 to 2,048 pixels.
- `frame: light` binds the kernel’s uniform at slot zero. Its struct starts
  with `mvp: mat4;` and `normalMatrix: mat3;` or skips both matrices with
  `reserved: [7]vec4;`. The remaining fields must match a prefix of the
  selected uniform block. Here the classifier and the shadow shader
  both read `sun` at byte 112.
- Bind storage arrays by shader field name. The element types and fixed
  lengths must match. Runtime-sized arrays accept a positive count.
  Each buffer can hold up to 16 MiB. Kernels can only read `upload`
  buffers. Each compute pass must write at least one `storage` or `history`
  buffer. Each of these buffers needs exactly one writer. The compiler
  rejects duplicate bindings, unused buffers and dependency cycles.
- Declare `buffer phases: history(u32, 64)` to carry state between
  dispatches. Bind it as `storage read_write phases: [64]u32`. The
  kernel can read the value it wrote last frame. Initialize every lane
  before its first read, including lanes for hidden objects. Index by a
  stable object ID so the history follows the object when draw order
  changes. The graph counts the 256 bytes against its memory budget.
- Use `geo.frontFacing` in a surface function to test triangle winding.
  For a single-sided surface, write `if !geo.frontFacing { discard }`.
  Selena exposes counterclockwise faces as front-facing across its
  WebGPU, Vulkan and Metal targets. Use the same test in a depth prepass.
- Read `geo.fragCoord.xy` in a surface function to anchor a pattern to
  pixel centers. The fragment stage exposes the rasterizer's position as
  a `vec4` in WGSL and Metal. It costs no extra varying.
- `indirect(poses, draws, 2)` splits the computed `vec4` instances into
  two equal ranges. For Lantern each range needs four `u32` values
  in `draws` for vertex count, instance count, first vertex and first
  instance. Lantern writes zero for first instance because each draw
  binds its own range. Supply one shared uniform block for up to 128
  batches, as in `shadows`, or one per batch for up to 16 batches, as in
  `surfaces`. Lantern uses a single `vec4` instance attribute, opaque
  blending and depth off.

### Upload orbit data from Kuda

The [producer](../examples/kuda/lantern/main.kd) fills the generated
`LanternOrbits` value on frame zero. Each row holds the orbit radius,
phase, angular speed and signed sphere radius. A negative sphere radius
selects ceramic. This first row places the central orb.

```kuda
var orbits: LanternOrbits
if !SetLanternOrbits(&mut orbits, 0, [0.0f32, 0.0f32, 0.0f32, -0.158f32]) {
    return false
}
```

The setter returns `false` for an out-of-bounds index or a nonfinite
component and leaves the row unchanged. Fill rows 1 through 63, then
call `UploadLanternOrbits(out, &s, &orbits)`.
The producer writes both material finishes with `geometry.PackFinish`.
On later frames, `projection.PackSun` packs just the light direction,
time and pixel size into one 16-byte update. The instance data and draw
counts stay on the GPU.

With these shaders, `check` reports 1,344 command bytes at setup and
560 on subsequent frames. The four initial writes add 96 command bytes.
Later frames add 24 command bytes for the light update. The full update
occupies 832 bytes including the header, alignment and attachment data.

### Cull a depth-tested mesh

[Meridian](../examples/kuda/meridian/scene.sel) uses the same `indirect`
syntax for a textured mesh. Its [hull material](../examples/kuda/meridian/hull.sel)
declares `instance pose : vec4` and reads mesh attributes in `vertex(geo)`.
Selena binds the mesh at vertex slot 0 and the index buffer once per
pass. It binds the compacted poses at slot 1 for each batch. Use a depth
attachment with depth test or write enabled. A depth-only pass requires
writes.

### Cull hidden meshes with hierarchical Z

Draw the opaque occluders with the current camera, reduce their combined
depth, then read the result in the kernel that writes the indirect draws.
[Meridian’s graph](../examples/kuda/meridian/scene.sel) can skip both passes
when the ships spread out.

```selena
resource occlusion: textureDepth2d(size)
buffer fleet: upload(vec4, 64)
buffer noDepth: upload(float, 1)
buffer pyramid: storage(float, 348161)

pass silhouette = when(occluders) render occluder(camera) indexed(13512, fleet, 3) -> depth(occlusion)
pass buildDepth = when(occluders) compute occluder.reduce(frame: camera, occlusionMap: occlusion,
    pyramid: pyramid) dispatch(tiles(32), tiles(32), 1)
```

`indexed(13512, fleet, 3)` draws the first 4,504 triangles once for each
selected pose, starting at row zero of `fleet`. The mesh occupies slot 0
and the instance rows occupy slot 1. The last argument sets the maximum
instance count. Both generated functions reject a count above three.
Use `indexed(13512)` for a single uninstanced mesh. The index count must
be a positive multiple of three and fit the bound mesh.

`when(occluders)` uses one shared count for all conditional passes. It
works on per-frame compute passes and direct, depth-only render passes.
At zero, the graph skips those passes. A compute pass that always runs
can read their output through a fallback such as
`pyramid: pyramid or noDepth`. Upload a zero to `noDepth` at setup.
The alternate bind group supplies it in place of the previous frame’s
pyramid. The cached sun pass always reads this zero.

In a compute block, declare
`@group(0) @binding(1) textureDepth2d occlusionMap;`.
Use `size(occlusionMap)` for the two unsigned dimensions and
`load(occlusionMap, x, y)` for a scalar depth at mip zero. Integer
coordinates clamp to the image edges. The generated Kuda group takes a
`gpu.DepthView` without a sampler.

The [reduction kernel](../examples/kuda/meridian/occluder.sel) uses 64
lanes per 32 × 32 tile. Each lane takes the maximum of 16 depth samples.
Shared memory combines those values into 8, 16 and 32 pixel blocks.
The four levels use fixed pitches for a maximum side of 2,048. The first
float stores `side + 4096 * occluders`. Once reduction finishes, the
graph reuses the depth texture for the main draw.

The [classifier](../examples/kuda/meridian/hull.sel) bounds each sphere
in screen space and pads the rectangle by half a pixel. It starts at
32 pixels and refines uncertain boundaries down to 4 pixels. It drops a
ship only when the nearest possible ship depth exceeds the farthest
depth of every covering block by more than 0.0001. A clear pixel has
depth 1. A sphere crossing the near plane stays visible.

The [Kuda producer](../examples/kuda/meridian/main.kd) estimates overlap
for the central ship and two flanking carriers from the camera direction.
It weighs the expected index savings against the cost of the depth draw
and the number of pixels to reduce. It favors the previous count near a
cutoff and skips the prepass on sudden camera moves. The GPU still tests
each ship. If any selected occluder is outside the frustum or lacks a
solid, full-detail color draw, the classifier keeps all frustum survivors.
The [Vulkan calibrator](../adapter/kuda/native/README.md#measure-gpu-time-and-calibrate-occlusion)
can lower the maximum count for a particular device and camera path.

### Cull meshlets across a large fleet

Run the [fleet generator](../examples/kuda/meridian/fleet/main.kd) from
the checkout. The generated project includes the same glTF model,
textures, camera and lighting as Meridian.

```sh
bin/kuda run examples/kuda/meridian/fleet -- dist/fleet
bin/kuda check dist/fleet/scene.sel
bin/kuda run dist/fleet/scene.sel
```

Use `--auto` after the output directory for [automatic mesh levels](#generate-mesh-levels-at-build-time).
For either source the producer requests 36 near, 18 medium and 10 far
meshlets. Upload the resulting table once.

```kuda
let clusters = @meshlets(36, 18, 10)
if clusters.len != 128 * 16 { return false; }
gpu.GpuOpWriteBuffer(out, s.clusters, 0, clusters)
```

Supply one positive count for each level, including the original mesh.
The sum may reach 64. A level must have at least one triangle per group.
The compiler divides each level into contiguous, nonempty triangle ranges
in the existing index order. It preserves the vertex IDs used for
material lookup. Each range occupies two consecutive `vec4` rows.

| Row | XYZ | W |
|---|---|---|
| `2 * i` | Local bounding sphere center | Radius padded outward |
| `2 * i + 1` | First index in the combined buffer, index count, zero-based level | UV tile class |

The class is zero when all U coordinates are below one, one when all
are at least one, and two for a mix. Meridian collapses stand vertices
in the second tile onto the local origin for scaled ships. It can skip
an entire stand meshlet and expands mixed bounds to include the origin.

The [fleet graph](../examples/kuda/meridian/fleet/graph.sel) first runs
16 workgroups of 64 ships. Each writes three ordered ranges of compacted
poses and their counts. The cached light consumes these 48 draws directly.
The first camera group can test whole ships against the three carriers
it owns. Other groups defer depth tests until all carrier states are ready.

```selena
pass cullPieces = compute meshlets.cullClusters(frame: camera, fleet: visible,
    history: viewHistory, clusters: clusters, instances: pieces, args: clusterDraw,
    pyramid: pyramid or noDepth, sourceArgs: shipDraw) dispatch(64, 1, 1)
```

One workgroup per meshlet reads only its detail level, including the
signed fade tags. It clips each sphere against the frustum. With depth
enabled, it chooses the finest pyramid level whose cell width covers
the padded box's longer side. The four corners then cover every touched
cell. Boxes wider than 32 pixels and near-plane intersections survive
the depth test. A zero occluder count binds the one-float fallback.

The shader preserves pose order within each meshlet and writes all five
indexed arguments, even for empty draws. Each draw has room for 1,024
poses, so the instance buffer occupies 1 MiB. At 2,048 pixels per side
the graph budgets 58,668,212 bytes for targets and buffers. Camera
updates still upload 80 bytes. Use the [paired replay](../adapter/kuda/native/README.md#check-meshlet-culling)
to compare against the same groups with meshlet rejection disabled.

### Traverse a scene and reject back-facing meshlets

```sh
bin/kuda run examples/kuda/meridian/fleet -- dist/spatial --spatial
bin/kuda check dist/spatial/scene.sel
bin/kuda run dist/spatial/scene.sel
```

Add `--auto` after `--spatial` for generated detail levels. The
[Kuda producer](../examples/kuda/meridian/fleet/spatial.kd) places
32,768 ships in 512 groups of 64. Each group is a leaf in a tree with
64 branches. It uploads the tree and poses once. Camera changes still
take 80 bytes per frame.

Declare `buffer fleet: mapped(vec4, 32768)` to write the half-MiB table
directly into the KGPU frame. `MapMeridianFleet` reserves one buffer
write and returns a zeroed view. Check that it fits, then fill it before
using the frame again. The view expires at submission. Omit the separate
upload call.

```kuda
var fleet = MapMeridianFleet(out, s)
if fleet.bytes.len == 0 { return false; }
if !SetMeridianFleet(&mut fleet, 0, [0.0f32, 0.0f32, 0.0f32, 1.0f32]) { return false; }
```

Use `@spatial_meshlets` to reorder whole triangles within each level.
Kuda groups triangles by their geometric normals and positions. It keeps
vertex IDs and winding intact. The counts follow the same rules as
`@meshlets`. Each record takes 48 bytes. The combined little-endian
`u32` index stream immediately follows the last record.

```kuda
let pieces = @spatial_meshlets(16, 10, 6)
if pieces.len <= 1536 { return false; }
gpu.GpuOpWriteBuffer(out, s.clusters, 0, pieces[0..1536])
return gpu.GpuUploadSpatialMesh(out, s.vertices, s.indices, data, extra, 3, pieces[1536..])
```

Use the first two rows of each record as in `@meshlets`. The third
`vec4` holds the cone axis in XYZ and the padded sine of its half-angle
in W. A value of one disables cone rejection. Index offsets start at
the first index after the records. Use the reordered indices for the
shadow, depth and color passes.

The [graph](../examples/kuda/meridian/fleet/spatial.sel) runs three
compute passes per view. It caches the light view and repeats the
camera passes as you move.

1. [Traverse](../examples/kuda/meridian/fleet/traverse.sel) tests
   branch spheres against the six frustum planes. It tests the eight
   children of each surviving branch and packs visible leaf IDs in order.
2. [Classify](../examples/kuda/meridian/fleet/visibility.sel) clears
   history for rejected leaves. It selects levels and advances fades for
   visible ships using stable ship IDs.
3. [Cull](../examples/kuda/meridian/fleet/meshlets.sel) reads the packed
   list. Each workgroup tests one meshlet across all surviving leaves.
   It applies the frustum, cone and optional depth tests, then writes
   poses and one indexed indirect command. The 32 draws can each hold
   every ship. The two views use separate 16 MiB instance buffers.

Only use a cone when the material is single-sided and the transform
preserves the cone. Here each ship has a positive uniform scale. With
`delta` pointing from the world sphere center to the eye, the shader
rejects a meshlet only if `dot(axis, delta) + radius` lies below
`-cone.w * length(delta)` by a small margin. The radius covers variation
in view direction across the meshlet. Mixed meshlets that deform when
the stand collapses skip this test. The shadow pass stays two-sided.

Use [paired replays](../adapter/kuda/native/README.md#check-spatial-traversal-and-normal-cones)
to measure tree, cone and combined savings on your GPU.

### Animate and refit a moving fleet

```sh
bin/kuda run examples/kuda/meridian/fleet -- dist/motion --motion
bin/kuda check dist/motion/scene.sel
bin/kuda run dist/motion/scene.sel
```

The [Kuda producer](../examples/kuda/meridian/fleet/motion.kd) sends
100,352 starting positions and scales once. The [render graph](../examples/kuda/meridian/fleet/motion/graph.sel)
then runs these steps on the GPU every tick.

1. [Animate](../examples/kuda/meridian/fleet/motion/animate.sel) moves
   each ship from its starting position. The three translation curves
   have per-ship phase offsets and repeat after 512 ticks. Each workgroup
   reduces 64 moving spheres into one enclosing sphere.
2. [Refit](../examples/kuda/meridian/fleet/motion/refit.sel) groups the
   1,568 new spheres into 196 parent spheres. The membership stays fixed.
   The camera and sun traverse the same updated hierarchy independently.
3. Each view selects detail from the complete levels, tests meshlets
   and writes ten indexed indirect draws. The optional depth pass reads
   the same moving poses. The camera can request up to three occluders
   from tick 16. A fading contributor disables depth rejection.

The shared vertex data and the complete coarsest index range arrive on
tick zero. Kuda reserves the full index buffer and fills it from the end
in pages of at most 1,365 triangles (16,380 bytes) per later tick. The
source is the bundled mesh. Streaming here controls GPU transfers and
when a level becomes usable. It needs no network or disk reads during play.

| Level source | Near / middle / far meshlets | Middle available | Near available |
|---|---|---|---|
| Authored | 3 / 2 / 5 | Tick 2 | Tick 6 |
| `--motion --auto` | 2 / 2 / 6 | Tick 3 | Tick 7 |

To stream another spatial mesh, pass the index order following the
48-byte meshlet records to `std.scene3d.GpuStreamSpatialMesh`. Use
the same page size and tick for both calls. In this example the ten
records occupy 480 bytes.

```kuda
let page = gpu.MeshStreamPage(data, extra, 3, 1365, tick)
if page.tier >= 3 { return 0; }
mesh.firstIndex = page.firstIndex
if page.count != 0 && !gpu.GpuStreamSpatialMesh(out, s.vertices, s.indices,
    data, extra, 3, pieces[480..], 1365, tick) { return 0; }
```

`offset` and `count` describe the current transfer in indices.
`firstIndex` points to the finest **complete** level, even when part of
the next level has arrived. Advance the tick only after recording succeeds.
Clamp both sides of each fade to the available levels and subtract
`firstIndex` from the start of each resident draw. Clear all five
indirect arguments for unavailable levels.

Once all pages arrive, the producer sends an 80-byte camera update and
four 32-bit words for the tick, finest level, replay control and first
index. The [replay checks](../adapter/kuda/native/README.md#check-the-moving-fleet)
verify the upload schedule and compare culling against flat traversal.

### Page geometry for a million ships

```sh
bin/kuda run examples/kuda/meridian/fleet -- dist/million --million
bin/kuda check dist/million/scene.sel
bin/kuda run dist/million/scene.sel
```

The [graph](../examples/kuda/meridian/fleet/million/graph.sel) animates
1,048,576 ships. Add `--auto` after `--million` to generate the detail
levels. Each frame has 21 indirect draws for the fleet, ten for shadows,
one for distant silhouettes and ten for meshes in the camera view.

#### Switch between silhouettes and meshes

The [distant shader](../examples/kuda/meridian/fleet/million/distant.sel)
generates position, roll and size for 948,224 ships. The GPU tests their
visibility, then [selects meshes](../examples/kuda/meridian/fleet/million/farview.sel)
when a ship's projected diameter reaches 0.90% of the viewport height.
Below 0.89% it switches back. An eight-step fade splits pixel coverage
between the mesh and its [billboard](../examples/kuda/meridian/fleet/million/impostor.sel).
Each visible ship keeps its own fade history as draw slots change.
Leaving the view resets it.

Up to 4,096 selected ships join the 100,352 near ships. A visible ship
keeps its slot until it finishes fading back to a billboard. The
[scan](../examples/kuda/meridian/fleet/million/farscan.sel) admits
newcomers in ID order. A waiting ship keeps its whole billboard
and starts at one-eighth mesh coverage when a slot opens.
The mesh hierarchy has room for
1,632 flights of 64 ships in 204 branches. At 512 pixels square and above,
the camera requests full detail for promoted ships that cover at least
1.15% of the viewport height. The sun chooses detail independently.

The [near shader](../examples/kuda/meridian/fleet/million/animate.sel)
rotates each hull around its own center and changes its scale. The fourth
pose component packs scale, yaw and the detail fade into 24 bits. The
sign selects the side of the fade. The camera, shadow and depth shaders
apply the same transform. Meshlet culling rotates the sphere centers and
normal cones with the hull. The cone test rounds both directions to a
1/1,024 grid so the dot product fits exactly in a 32-bit float. Two
extra grid steps account for rounding and keep grazing triangles visible.

#### Feed the vertex cache

One hull supplies the whole fleet. Meridian sets a **400 KiB geometry
budget** for the vertex cache, staging buffer, vertex directory and
combined index buffer. `MeshDemandWindow` charges the full allocations
before any upload. It returns zero bytes if they exceed the budget.
The authored levels use 311,460 bytes and the generated levels use
349,584 bytes. Dropping detail frees ranks for reuse within those
allocations.

The graph has a separate 128 MiB limit. At 2,048 × 2,048, `bin/kuda check`
counts 127,534,576 bytes for its buffers and targets. This figure excludes
external resources such as the model textures and index buffer, command
storage and driver overhead.

1. Call `std.scene3d.MeshVertexDirectory` with the spatial index order,
   one scratch byte per vertex and a destination of
   `4 * (levels + 1 + vertexCount)` bytes. The directory records
   cumulative vertex counts from coarse to fine, the page size and
   original vertex IDs in order of first use.
2. Pass the previous view's demand to `MeshDemandWindow`. Keep the
   returned index cursor and ready vertex count for the next tick.
   Below 96 pixels the example requests only coarse detail. Below
   192 pixels or with an end-on view it caps detail at the middle level.
3. Use `GpuStreamSpatialWindow` to send new vertices through a reusable
   2,560-vertex staging buffer. Of 4,241 vertices, the first frame sends
   718 for authored levels or 2,449 for generated levels. Later frames
   send at most 768 vertices and 1,365 triangles each.
4. The [fill shader](../examples/kuda/meridian/fleet/million/fill.sel)
   restores original vertex IDs and clears retired records. The GPU
   [publishes](../examples/kuda/meridian/fleet/million/request.sel) only
   levels with complete vertex and index ranges. The coarse hull stays
   available. Turning back reloads finer vertices and reuses uploaded indices.

Use `vertices(buffer)` after an indexed draw to bind a computed mesh.
Each vertex occupies two consecutive `vec4` records for position,
normal and UV. The compiler schedules the writer before the draw.

```selena
pass sun = render shadow(light) indirect(casters, shadowDraw, 10)
    vertices(resident) -> depth(atlas)
```

When no geometry changes, a tick uploads 80 camera bytes and a 16-byte
clock. Run the [native comparisons](../adapter/kuda/native/README.md#force-geometry-eviction)
to check eviction, recovery and billboard coverage under load.

#### Read geometry from disk

```sh
bin/kuda selena --stream --native dist/million dist/million-native
```

The generated Kuda project uses `@paged_meshlets(3, 2, 5)` with authored
levels or `@paged_meshlets(2, 2, 6)` with generated levels. This variant
of `@spatial_meshlets` targets the windowed producer above. The native
compiler packs vertices in first-use order followed by spatial indices.
It embeds the directory, material table, texture data and meshlet bounds.

For both `--million` and `--million --auto`, keep `scene.pages` beside
`producer` and run it from that directory. The [Kuda reader](../adapter/kuda/compiler/pagereader.kd)
uses synchronous `fs.pread` calls for the 4 KiB blocks a request touches.
It checks each block against a SHA-256 digest embedded in the executable.
If a requested block is missing or corrupt, the producer rejects that
frame before submission. Frames that need no geometry make no page reads.
The browser bundles the geometry. Both paths produce identical KGPU
command bytes for the same project and input packets.

### Share a geometry heap across aircraft

Generate 1,048,576 aircraft from the 16 Kuda models in
[ships.kd](../examples/kuda/meridian/fleet/ships.kd) and
[hangar.kd](../examples/kuda/meridian/fleet/hangar.kd). Use a fresh
directory and the [current integrated compiler](#build-the-compiler).

```sh
bin/kuda run examples/kuda/meridian/fleet -- dist/convoy --convoy
bin/kuda run dist/convoy/scene.sel
```

The [producer](../examples/kuda/meridian/fleet/convoy.kd) keeps a coarse
mesh of 96 vertices per aircraft on the GPU. The middle and fine levels
share a 180 KiB heap. Each middle page is the parent of one fine page.
The GPU can request the child once the parent arrives. An aircraft
can draw its coarse mesh whenever both pages are missing.

The [request shader](../examples/kuda/meridian/fleet/convoy/request.sel)
ranks 16 animated leaders by projected radius and distance from the
center of the screen. It gives previous choices a 2.5% bonus to reduce
churn. It reserves space for the middle and fine meshes of up to three
leaders. With spare blocks, it can prefetch up to two middle meshes.

Prediction uses two nonzero observations. If the score rises by more
than 0.0001, the shader extends that change six frames ahead. An estimate
of at least 0.35 qualifies for prefetch. Requests for current detail
always come first. Use `--convoy-demand` in place of `--convoy` to
[measure the difference](../adapter/kuda/native/README.md#check-the-shared-geometry-cache)
on a recorded sweep.

The heap contains 120 blocks of 48 vertices each. The GPU rounds each
allocation up to a block boundary. It checks that an incoming page is
still wanted, then evicts the oldest unwanted pages until the new one
fits. Evicting a parent takes its child out of the heap too.
The [copy shader](../examples/kuda/meridian/fleet/convoy/fill.sel)
slides surviving ranges toward the start of the heap before copying the
arrival. Each vertex occupies two `vec4` values. Each of the 96 lanes
copies every 96th value in increasing address order. Source and destination
addresses stay on the same lane, even when they overlap. Camera, shadow and depth
draws use the updated offsets and the exact vertex counts.

The fourth clock word carries the viewport width in pixels. Before
compacting the distant fleet, the GPU drops silhouettes narrower than
0.6 pixels. The cutoff never exceeds 0.0088 of the viewport width, so
ships in the mesh handoff range keep their silhouettes through the fade.
Below 128 pixels, the GPU requests no pages.

```kuda
let pinned = @mesh_bank(16, 96, 264, 2880, tree(5760), 409600)
```

`@mesh_bank(assets, coarse, middle, page, tree(vertices), budget)` takes
positive decimal literals. Use one bank per producer in place of meshlet
expressions, `@mesh_lod` or embedded `levels.bin`.

- Use `assets <= 16` and `coarse < middle < page <= 8192`.
- Count vertices per asset. Coarse and middle counts must be multiples
  of three. All pinned vertices together must fit in one staging page.
- `tree(vertices)` pins only coarse meshes and streams two pages per
  model. `heap(vertices)` pins coarse and middle meshes and streams one
  fine page per model. For either heap, choose a multiple of three up to
  131,072 that fits the largest complete triangle list allowed by `page`.
  A plain number sets a fixed count of fine slots smaller than `assets`.
- Budget in bytes. Here `BankBytes` charges 354,880 for 7,296 resident
  vertices, one staging page, 7,296 indices and 64 bytes of GPU feedback.
  Cone cuts, relocation records, the heap directory, forecast history
  and two traversal maps add 768 bytes. The total is **355,648 of
  409,600 bytes**. Simulation, textures and render targets have separate
  allocations.

`BankPinnedVertices` gives the start of the heap and `BankHeapVertices`
gives its capacity. Their sum is `BankVertices`. Keep the graph's buffer
sizes, draw ranges and allocation limits in sync with the declaration.

Place `mesh0.bin` through `mesh15.bin` beside `main.kd`. Each file holds
coarse, middle and fine triangle lists in order. Write eight finite
little-endian `f32` values per vertex for position XYZ, nonzero normal
XYZ and UV. Supply at least one complete triangle per level. Zero-fill
unused coarse and middle records. The fine tier can end after its last
triangle or include trailing zero records up to the page limit.

Kuda packs the 16 coarse meshes into `pinned.bin` (49,152 bytes).
The `KMB2` archive in `scene.pages` starts with the four magic bytes,
a little-endian `u32` page count and one more `u32` offset than there are
pages. Each offset is an absolute byte position. The last is the file
size. The compiler trims padding and embeds the directory and one
digest per page in the producer. IDs 1–16 are the middle pages in
model order. IDs 17–32 are their fine children.

| Model | Middle triangles | Fine triangles | Fine page bytes |
| --- | ---: | ---: | ---: |
| Airship | 84 | 840 | 80,640 |
| Biplane | 86 | 846 | 81,216 |
| Twin-hull packet | 88 | 620 | 59,520 |
| Racer | 88 | 548 | 52,608 |
| Glider | 88 | 304 | 29,184 |
| Seaplane | 88 | 420 | 40,320 |
| Delta-wing interceptor | 80 | 552 | 52,992 |
| Twin-boom courier | 82 | 544 | 52,224 |
| Autogyro | 82 | 494 | 47,424 |
| Flying boat | 82 | 696 | 66,816 |
| Solar surveyor | 88 | 340 | 32,640 |
| Heavy-lift helicopter | 84 | 580 | 55,680 |
| Rocket plane | 80 | 684 | 65,664 |
| Triplane | 76 | 668 | 64,128 |
| Shuttle | 80 | 650 | 62,400 |
| Aerostat | 84 | 536 | 51,456 |

`AssetCount` is the number of pages. `AssetBytes` caps a transfer at
92,160 bytes. Use `MeshBankBytes(id)` for the payload length. This
archive contains 128,640 bytes of middle meshes, 894,912 bytes of fine
meshes and a 140-byte directory. Alignment padding stays on the GPU.

Call `MeshTreeStream(order, prior, dst)` every tick. Give it a slice of
distinct `u8` page IDs in descending priority, the previous `u32` pending
mask and a staging window of exactly `AssetBytes` bytes. Bit 0 of the
mask represents ID 1. An empty slice drops all requests. A repeated,
zero or out-of-range ID fails the call.

```kuda
let ticket = MeshTreeStream(order, prior, landing[..])
let ready = (ticket & 255) as u32
if ready > AssetCount { return 0; }
let pending = (ticket >> 8) as u32
```

Shift the `u64` ticket before narrowing it to preserve page 32. For
the one-page-per-model layouts, `MeshBankStream` still returns a
`u32` ticket.

Keep `pending` for the next tick. If `ready` is zero, keep drawing
resident geometry. Otherwise upload the first `MeshBankBytes(ready)`
bytes. Exclude delivered IDs from `order` until a new GPU sample covers
the frame that offered them. The convoy tracks each upload separately
so a delayed reply cannot trigger a duplicate read.

Two native workers can read in parallel. Each has an independent request
pipe, serial number and reply file. The worker verifies the page against
the embedded digest. A request that leaves the first two positions loses
its ticket. The producer discards its eventual reply, even if that ID
has since returned. Either worker can supply the next upload. If both
finish, the higher-ranked page goes first. Only one staging window
counts against the GPU budget.

For a single request, `MeshBankPoll(wanted, prior, dst)` still takes
one pending ID. Clear the prior ID after delivery. Request 0 drops
demand. The low byte of each API's result is `AssetCount + 1` on failure.

#### Send GPU requests back to Kuda

Declare one `buffer requests: feedback(u32, 16)` in the graph. Its
compute writer sees the previous frame's values like a history buffer.
The player returns the 64 bytes to the producer through
`@export("scene_feedback")`. The convoy names this function
`SceneFeedback(mut state: []mut u8, event: []u8) -> u32`. Return 1 to
accept a sample. The convoy uses the following zero-based words.

| Words | Contents |
| --- | --- |
| 0–3 | Resident page mask, allocated vertices, accepted page and demand mask |
| 4 | Cumulative vertices moved by compaction |
| 5 | Admissions in bits 0–9, evictions in bits 10–19 and compactions in bits 20–29. Each counter wraps at 1,024 |
| 6 | Predicted middle pages |
| 7 | Checksum of the 32 ranges in the GPU directory |
| 8–13 | Reserved, zero |
| 14 | Frame serial, starting at one |
| 15 | Up to five eligible page IDs in priority order, six bits per ID starting at the low end |

Word 2 is zero without an admission and 33 for the initial pinned
upload. A demand mask includes both levels of each selected model.
The queue lists only the first missing page on each path. For example,
`0x801` requests page 1 then page 32. Page 16 must already be present
for page 32 to qualify. Kuda rejects missing, duplicate and ineligible
IDs, and requires predictions to follow demand. A late reply cannot
roll back a newer decision.

WebGPU keeps up to three 64-byte readbacks in flight. If all are busy
it skips that sample and keeps drawing. The browser serves pages from
Wasm. [Native Vulkan](../adapter/kuda/native/README.md#check-the-shared-geometry-cache)
returns the oldest reply as each three-frame window fills. Kuda drains
the remaining replies at the end of the capture. For deterministic
comparisons with Wasm, pass `--sync-pages` to replay. This selects
one-frame feedback and synchronous page reads.

The four `u32` clock words keep rendering independent of motion.

| Word | Contents |
| --- | --- |
| 0 | Render tick, starting at zero |
| 1 | Offered page in bits 0–7 and its vertex count in bits 8–19. When bit 31 is set, bits 20–28 carry the simulation phase |
| 2 | Two pending page IDs in bits 0–5 and 6–11, low 16 bits of the feedback serial in bits 12–27, prediction disabled in bit 28 and culling controls above it |
| 3 | Viewport width in pixels |

#### Advance a simulation at a fixed rate

Use `std.selena.AdvanceSimulation` to run animation or game updates at
a fixed rate while rendering at the display rate. Start with a remainder
of zero and carry it between frames. For example, a 60 Hz simulation
can cap catch-up work at four steps per draw.

```kuda
import std.selena as sim

func update(mut clock: []mut u32, elapsedMicros: u32) -> bool {
    if clock.len < 2 { return false; }
    let delta = sim.AdvanceSimulation(clock[1], elapsedMicros, 60, 4)
    if !delta.valid { return false; }
    clock[0] += delta.steps
    clock[1] = delta.remainder
    return true
}
```

A procedural pose can sample the new tick directly. For a simulation
that depends on its previous state, run the update once per returned
step. `remainder` counts millionths of a step. `dropped` counts discarded
whole steps above the cap. A rate outside 1–1,000 Hz, a zero cap or
a remainder of 1,000,000 or more produces `valid == false`.

The convoy's browser preview appends a little-endian `u32` elapsed time
in microseconds to the 12-byte pointer packet. The camera and both
animation kernels follow the simulation tick. A paused input sends
zero elapsed time, so a camera change or page arrival can redraw the
scene without advancing motion. Native recordings and untimed browser
calls use 12 bytes and advance one tick per frame.

A timed producer can export `scene_redraw(state: []u8, extra: u32) -> u32`.
The paused preview waits for the latest feedback, then asks the producer
whether to draw again with zero elapsed time. Return 1 to continue or 0
to stop. The first query uses `extra == 0`. New input cancels the old
sequence. The convoy allows 16 draws for two detail transitions and
extends that window for late arrivals, up to 48 extra draws in total.

#### Cull heterogeneous meshes

The [Kuda generator](../examples/kuda/meridian/fleet/hiz.kd) splits each
model level into a mixed batch and triangles whose face normals fit a
cone around local negative Z. Regenerate the project when changing
models so the 48 ranges match the geometry. The camera can omit
the cone batch when it faces away. Shadows stay two-sided.

Up to 16 leaders write the depth prepass using their actual resident
geometry. A fading leader cannot occlude other ships. The
[culling shader](../examples/kuda/meridian/fleet/convoy/meshlets.sel)
tests padded bounds against the depth pyramid. It keeps oversized or
near-plane-crossing bounds visible.

### Generate mesh levels at build time

Put a [static model](#import-a-static-gltf-model) beside the stream
producer. In `main.kd`, ask Kuda for three levels including the original.

```kuda
let data = @embed_bytes("scene.ksm")
let extra = @mesh_lod(3)
let mesh = gpu.ReadMeshLOD(data, extra, 3)
if mesh.partCount == 0 { return 0; }
```

The stream compiler handles one `@mesh_lod(N)` expression per producer.
Use an integer literal from 2 through 16. Keep the same count in the
mesh calls, classifier and indirect draws. The compiler generates
the extra indices privately, includes them in the stream digest and
budgets for their upload. It leaves the source directory unchanged.
The shipped app only needs the packed geometry and the extra indices.

To save the same indices for inspection or editing, choose a new output
file and run

```sh
bin/kuda selena --lod 3 examples/kuda/meridian/scene.gltf airship-levels.bin
```

The simplifier contracts edges onto existing vertices. It favors short
edges and small changes to surface shape, normals and UVs. It pins
coincident seam vertices, keeps material ranges separate and rejects
collapses that flip triangles or create duplicates. It aims to halve
the triangle count at each step. If geometry limits the reduction, it
spreads the available collapses across the requested levels.

For example, Meridian's 4,504 triangles reduce to 3,034 and 2,043 with
all eight materials. The [automatic project example](../adapter/kuda/native/README.md#check-detail-transitions)
uses the same scene and camera as the authored version. If the mesh has
duplicate or zero-area faces, repair them first. If too few edges can
collapse safely, request fewer levels or supply authored indices.

### Choose mesh detail on the GPU

Run `bin/kuda run --target=native --no-cache examples/kuda/meridian/model`
to regenerate the [airship](../examples/kuda/meridian/model/levels.kd).
The generator keeps the original glTF mesh and writes two shorter
triangle lists to `levels.bin`. It follows the hull's material seams and
drops the display stand from both lower levels.

To supply your own levels, export 2–16 including the original. Put
`levels.bin` beside `main.kd` and `scene.gltf` or `scene.glb`. Replace
`@mesh_lod(3)` with the corresponding `@embed_bytes` expression
in the [Kuda producer](../examples/kuda/meridian/main.kd) to include it
in the stream digest and frame budget.

```kuda
let data = @embed_bytes("scene.ksm")
let extra = @embed_bytes("levels.bin")
let mesh = gpu.ReadMeshLOD(data, extra, 3)
if mesh.partCount == 0 { return 0; }
```

The file contains little-endian `u32` values. Start with one index count
per additional level, then append all lower-detail indices in level order.
Each count must be a positive multiple of three and smaller than the
preceding count. Use global vertex numbers in the packed mesh. For KSM2,
all three vertices of a triangle must belong to the same material. The
combined index buffer can occupy up to 16 MiB.

Call `GpuUploadMeshLOD` once with the two source slices. For each level,
use `MeshLODCount` to fill the graph's `levels` upload. Pass the combined
mesh to `DrawMeridian` so the index binding covers every level.

```selena
buffer levels: upload(u32, 3)
buffer visible: storage(vec4, 192)
buffer shipDraw: storage(u32, 15)
buffer viewHistory: history(u32, 64)

pass cullView = compute hull.classify(frame: camera, fleet: fleet,
    bounds: bounds, levels: levels, instances: visible, args: shipDraw,
    history: viewHistory, pyramid: pyramid or noDepth) dispatch(1, 1, 1)
pass ship = render hull(camera, atlas: atlas, paintMap: paint,
                        finishMap: finish, skyMap: probe)
    indirect(visible, shipDraw, 3) -> load(color), depth(depth)
```

The [compute shader](../examples/kuda/meridian/hull.sel) tests each sphere
against the six clip planes. It estimates the sphere's diameter in pixels
by multiplying its world radius by the length of the vertical projection
row's XYZ vector and the viewport height, then dividing by clip-space
`w`. Meridian uses these cutoffs when a ship first appears on its
896-pixel canvas.

| Level | Projected diameter | Triangles | Index count | First index |
|---|---|---:|---:|---:|
| Near | At least 160 px | 4,504 | 13,512 | 0 |
| Medium | 56 px to under 160 px | 1,406 | 4,218 | 13,512 |
| Far | Under 56 px | 494 | 1,482 | 17,730 |

On smaller targets Kuda caps the cutoffs at 50% and 9.5% of the viewport
height. The two flanking carriers keep their full mesh in the camera
view even when occlusion is off. A single prefix scan uses one byte per
level to count up to 64 poses each. It preserves source order within each
level. The light pass reuses the kernel with a separate matrix and output
buffers.

Each batch binds a 64-pose range and consumes five `u32` words. Write the
index count, instance count, first index, signed base vertex bits and
first instance. Write all five even for an empty batch. Meridian keeps
both base vertex and first instance at zero, so devices without
`indirect-first-instance` can run the scene.

The [native checks](../adapter/kuda/native/README.md#check-mesh-culling)
compare the result with full-detail and unculled draws, then check how
the GPU changes detail at a larger resolution.

### Fade between detail levels

Move the camera back and forth near the 160-pixel boundary. A near ship
stays near until it shrinks below 147.2 pixels. A medium ship stays
medium until it reaches 172.8 pixels. This 8% margin on either side of
each cutoff prevents small camera movements from repeatedly switching
the mesh.

The classifier stores the destination level and fade step in a single
`u32` per ship. The camera packs `2 * occluders + warm` into `eye.w`,
where `warm` is zero at startup and one on later frames.
A ship outside the frustum clears its history. When
it reappears, the classifier selects the appropriate level immediately.
Ships inside the frustum advance their fades even when the depth test
skips their draws. The static light uses an independent buffer and only
runs at startup.

Each adjacent transition takes eight frames in view. Reversing direction
continues from the current step. A jump across two levels passes through
the middle one. During the seven intermediate steps the ship appears in
both adjacent batches. The three indirect draws keep their usual sizes
and no CPU readback is needed.

Meridian uses scales in `(0, 1]`. For a blending pose it packs the fade
step and half the scale into `pose.w`, negative for the finer draw and
positive for the coarser draw. The vertex shader recovers both values.
At each step a 4 × 4 Bayer pattern assigns two more pixels to the coarser
level. Complementary discard tests use `geo.fragCoord` so each shared
pixel belongs to exactly one draw. The [motion check](../adapter/kuda/native/README.md#check-detail-transitions)
exercises both directions and measures coverage after antialiasing.

## Try a lit material

With the [integrated compiler](#build-the-compiler) on your PATH, run

```sh
kuda run examples/kuda/studio.sel
```

Open [the preview](http://127.0.0.1:8000/) and select **Split**. Both objects
share the brass inlay. Each has its own tint for the enamel. The
[shader](../examples/kuda/studio.sel) uses a surface function like this one.

```selena
surface(geo) -> Surface {
    let enamel = withClearcoat(pbr(tint.rgb, 0.37, 0.0), 0.9, 0.15)
    let brass = pbr(vec3(0.96, 0.61, 0.19), 0.27, 1.0)
    let line = aaStep(0.5, length(geo.plane))
    return mixSurface(enamel, brass, line)
}
```

The vertex stage writes a `vec2` varying named `plane`. For a `Surface`
return the Kuda compiler supplies two fixed lights, a sky gradient, GGX
highlights, roughness filtering, a filmic tone curve and sRGB encoding
for the preview's unorm target. Supply base colors in linear space.
Use `withNormal` for a view-space normal, `withEmissive` for radiance and
`withOcclusion` for ambient visibility. `filteredNoise(vec2)` fades four
octaves with pixel footprint. `reliefNormal(height, strength)` uses screen
derivatives and `aaStep(edge, value)` smooths a threshold across a pixel.
A `color` return writes RGB directly and skips the lighting code.

## Run the scene

After [building the integrated compiler](#build-the-compiler), run these
commands from the checkout root.

```sh
export PATH="$PWD/bin:$PATH"
kuda run examples/kuda/scene.sel
```

Open [the scene](http://127.0.0.1:8000/) in a WebGPU browser. Each run
compiles a fresh preview in a temporary directory and serves it until you
press Ctrl+C. With `kuda` on your PATH, you can run it from any directory
by passing the path to a [compatible](#render-through-stdscene3d) `.sel` file. For an HTTP check that uses an ephemeral loopback port
and exits, run `kuda run examples/kuda/scene.sel -- check`.

In the integrated compiler, ordinary scripts and previews run until they
exit or you interrupt them. Set a deadline explicitly when you need one,
as in `kuda run --timeout=30s serve.kd -- check`.

Enable **Animate** and compare these modes after the initial resource
uploads. Each pair uses the same 64 triangles and two tints. The
[WebGPU check](#check-browser-output) compares every RGBA byte at matching
animation ticks.

| Scene | Modes | Draws per frame | KGPU bytes per frame |
|---|---|---:|---:|
| Grid | **Alternating** (66) → **Grouped** (67) | 64 → 2 | 4,352 → 1,376 |
| Stacks | **Ordered** (68) → **Batched** (69) | 64 → 4 | 4,352 → 1,472 |
| One moving | **Full** (70) → **Sparse** (71) | 3 → 3 | 1,424 → 416 |

Each stack has four overlapping triangles. Kuda draws one layer across
all 16 stacks at a time, preserving the order within each stack.

In **One moving**, only the orange triangle changes size. Both modes draw
27 teal triangles, one orange triangle and 36 teal triangles. On the first
tick both upload 1,024 bytes of poses. On the next tick **Sparse** writes
16 bytes at offset 432 and reuses the other 63 poses. The **KGPU frame**
counter includes commands and uploads.

Under **Edit only**, **Camera** (72) pans the view and **Tint** (73)
changes the orange triangle's color. Both keep the same 64 poses and
three draws. After setup, **Camera** updates two uniform buffers in a
688-byte KGPU frame. **Tint** updates one in a 528-byte frame. Neither
uploads poses.

Measure **Full** and **Sparse** on the CPU with the
[native benchmark](../adapter/kuda/native/README.md#measure-frame-encoding).

```sh
kuda run adapter/kuda/native/check.kd -- bench
```

It times Kuda's scene generation, validation and KGPU encoding. It runs
without a GPU and reports nanoseconds per frame.

To keep the build, use the checkout's [preview script](../serve.kd).
It builds `dist/scene` on first use and serves it until you press Ctrl+C.

```sh
kuda run serve.kd
```

Run `kuda run serve.kd -- check` to test the script's HTTP responses.
To serve a separate build, choose a new output directory and pass it to
the script.

```sh
kuda selena --scene examples/kuda/scene.sel dist/paint
kuda run serve.kd -- dist/paint
```

## Build the compiler

Building the integrated CLI needs Kuda 0.12 or 0.13, Go 1.26.11 or later, access to the
pinned module and Go dependencies, and a fresh output path. If you have
`ftlc`, run the Kuda bootstrap from the Selena checkout.

```sh
kuda run adapter/kuda/bootstrap -- bin/kuda
```

On Linux without `ftlc`, compile the same package with GCC.

```sh
kuda build --target=bin --cc=gcc -o bin/assemble adapter/kuda/bootstrap
bin/assemble bin/kuda
```

On Apple Silicon, use Clang. The first two commands generate a private
compatibility header for the Linux-only signal call in stock Kuda 0.12.0.
Only the assembly step needs that header.

```sh
kuda build --target=bin --cc=clang -o bin/prepare adapter/kuda/darwin.kd
bin/prepare
CPATH="$PWD/bin/compat" kuda build --target=bin --cc=clang -o bin/assemble adapter/kuda/bootstrap
bin/assemble bin/kuda
```

Put the integrated compiler first on your PATH from the checkout root.

```sh
export PATH="$PWD/bin:$PATH"
```

When the preview and native KudaScript runners launch a compiler, they
use `KUDA` if set, then `bin/kuda` if present, then `kuda` on your PATH.
The integrated compiler can run ordinary scripts with GCC on Linux or
Clang on macOS if `ftlc` is absent. Scripts with `@assert_fact` still
require `ftlc`.

The compiler build checks Kuda v0.12.0 against its Go module checksum. It uses
a temporary directory to register `std.scene3d` and `std.selena`, embed the
Kuda shader compiler and extend the KGPU player. The Go toolchain builds
the pinned Kuda CLI. The integrated CLI has no Go Selena or GoSX dependency.
Upstream sources and the module cache stay intact.

## Compile directly in Kuda

```sh
kuda selena examples/kuda/cull.sel dist/compact
kuda selena --scene examples/kuda/aurora.sel dist/aurora
kuda selena --self-test
```

The [Kuda compiler](../adapter/kuda/compiler/) parses each material expression
once. It resolves locals and parameters, checks types and writes both WGSL
and Metal from the typed expression. The same layout drives shader uniforms,
the plan and the generated Kuda defaults. The compute path accepts one
optional block with consecutive group-zero bindings and one-dimensional
kernels. It still relies on device compilers for kernel expression checks.

- For a mesh, omit the vertex function. Pass a 32-byte vertex with position
  and normal as three floats each and UV as two floats. Positions are in
  world space. Supply the column-major view-projection matrix at byte 0
  and a padded normal matrix at byte 64. Depth testing and writes are on.
- For procedural geometry, supply a vertex function and assign every varying.
  Declare up to eight scalar or vector instance fields and twelve varyings.
  A `kind screen` material without a vertex function draws a full-screen
  triangle. `screen.uv` starts at the top left.
- Parameters start at byte 112. Use `float`, `vec2`, `vec3`, `vec4`,
  `color`, `Sun`, numeric arrays, `texture2d` or `textureCube`. Numeric
  array elements have a 16-byte stride. Read offsets from
  `plan.layout.uniformBlock.fields`. A texture named `albedo` uses
  bindings named `albedo` and `sam_albedo`.
- Use typed functions before the material, immutable `let` or mutable
  `var`, `if`, `else`, `for`, `break`, early returns and conditional
  expressions. See [functions](../examples/composed.sel),
  [texture sampling](../examples/textured.sel) and
  [uniform arrays](../testdata/conformance/uniform-array-narrow.sel).

- Use `context` to mark engine input fields. Matrix defaults are column-major.
  A `mat3` uses three 16-byte columns. Read a cascade with
  `sampleDepth(shadowMap, uv, layer)`. See the [self-contained lighting
  material](../examples/scene-lit.sel) for directional and point lights,
  two shadow arrays and fog.
- In `vertex(geo)`, read mesh attributes and assign every declared varying.
  Use `sampleLevel` for explicit mip selection or `load(texture, x, y)`
  for integer texels. Float32 data textures omit the sampler.
- A [points material](../testdata/conformance/glow-points.sel) draws six
  vertices per instance. Pack position XYZ, pixel size and RGBA as eight
  floats. Supply the view-projection matrix, `pointView0` through
  `pointView2` as model-view rows, and `pointViewport` as width, height,
  minimum and maximum pixel size. A zero maximum disables the upper limit.
  `pointParams` holds opacity, fog density, the perspective flag and size scale.

Linked Go material modules and standalone Elio files still use the
[legacy tools](legacy-go.md). The Kuda compiler accepts embedded compute
blocks in Selena source.

## Render through std.scene3d

`-scene` adds `scene.kd`, `render.wgsl`, `scene.digest` and `scene.mjs` to
the shader package. The digest is the binary SHA-256 of `plan.json`.
With `-web`, the compiler builds the [Kuda producer](../examples/kuda/scene/)
against this package with `kuda web-build --scene3d`. This adds the demo page,
`scene.wasm` and Kuda's generated `scene.js` player. Keep the files from
one build together.

For your own scene, start with a full KSCN v1 snapshot. The
[Kuda producer](../examples/kuda/scene/batch.kd) accepts it through
`Batch(state, snapshot, out)`. It calls `std.scene3d.SceneApplyWire` to
validate the packet and returns the number of KGPU v2 bytes written to
`out`. Give each player 4,096 zeroed state bytes and keep the state, packet
and output separate. On invalid input or insufficient space, `Batch` returns
zero and leaves all state unchanged. If the output was too small, retry
with a larger buffer and the same frame ID.

- Start with a positive epoch and increasing positive frame IDs. Choose
  1–64 objects and increase the epoch whenever that count changes.
  Each object has a translation, equal positive scales on X and Y, unit
  scale on Z, one identity instance and a tint. The camera supplies view
  and projection matrices. This profile does not support rotation.
- The shader generates three vertices from `vertexIndex`. Its one instance
  attribute at location 0 is a `vec4` holding x, y, scale and z. Group 0,
  binding 0 holds 128 bytes including the camera transform, an identity
  normal matrix and `param tint : vec4` at byte 112. The profile uses one
  opaque color target without depth or textures.
- Raw KSCN snapshots preserve object order. Adjacent objects with
  identical tints use one draw. Separated runs of the same tint share one
  uniform buffer and bind group. Kuda retains the pipeline and skips
  unchanged uniforms. A camera change invalidates cached uniforms,
  including inactive groups.

### Draw up to 256 objects

With the integrated compiler, give `std.scene3d.SceneEncodeFrameV2` (KSCN v1)
or `std.scene3d.SceneEncodeMeshFrameV2` (mesh v2) **16 KiB of zeroed state**
per scene. Keep the same state size across frames. The player generated by
`kuda web-build --scene3d` reserves 16 KiB each for current and pending state.
If your app shares state with an input handler, keep its data outside the
scene slice. The packet limit stays at 1 MiB.

Existing callers that pass a 4 KiB slice keep the 64-object limit. ScenePaint's
`Batch` also uses a 64-object mask. For larger scenes, use the encoders
directly, as in the [mesh example](../adapter/kuda/testdata/capacity/main.kd).
It draws a 16-by-16 grid and hides the last mesh with one draw-count edit.

### Send camera, transform and tint edits

Start with a plain KSCN snapshot in object order. A 64-object snapshot
takes 11,700 bytes. Subsequent packets can combine any of these edits
under one 48-byte KSCN v1 header. These sizes describe the input to
`Batch`, before it generates the GPU commands.

| Section in wire order | Records | Bytes per record | Packet with one edit |
|---|---|---:|---:|
| Camera | Up to one | 132 | 180 bytes |
| Transform | Up to one per object | 68 | 116 bytes |
| Material (RGBA tint) | Up to one per object | 32 | 80 bytes |

Keep the epoch and object count, increase the frame ID and include at
least one record. Set the instance count to zero. Within each object
section, write strictly increasing IDs from 1 through the object count.
The same ID can occur in both sections. Use finite values and keep
roughness, metallic and material flags at zero. Seal the packet after the
last record to set its length and CRC.

Send a new full snapshot for a new epoch or a change in object count.
After grouping or supplying bounds, restore a plain full snapshot before
resuming edits. The producer retains unchanged objects and refreshes a
dormant tint's camera uniform when the tint returns.

This 148-byte packet moves and recolors object 28 in a 64-object scene.
Pass a column-major model matrix as 16 floats.

```kuda
pkg updates

import std.scene3d
import std.selena as shader

func Update28(mut dst: []mut u8, id: u64, epoch: u32, model: []f32) -> usize {
    var columns: [64]u8
    if dst.len < 148 || !shader.PackMat4(columns[0..64], 0, model) {
        return 0
    }
    var p = scene3d.SceneBeginWire(dst, id, epoch, 64, 0, 1, 1, 0)
    p = scene3d.ScenePutTransform(dst, p, 28, columns[0..64].as_bytes())
    p = scene3d.ScenePutMaterial(dst, p, 28, 1.0f32, 0.25f32, 0.0625f32, 1.0f32, 0.0f32, 0.0f32, 0)
    return scene3d.SceneSealWire(dst, p)
}
```

When `Update28` returns a positive length `n`, pass `dst[0..n]` to the
same player's `Batch` call. To include a camera, reserve another 132 bytes,
set the camera count to one and call `ScenePutCamera` before writing any
transforms. The [demo producer](../examples/kuda/scene/main.kd) shows
camera-only and tint-only packets.

### Update only changed poses

For a custom KGPU producer, call
`std.selena.PoseUpdates(spans, previous, current)` on the final draw order.
Each pose occupies 16 bytes. Supply 1–64 rows in `current` and the same
number in `previous`, or leave `previous` empty for a full upload. Use a
separate `[8]usize` array for up to four `[startByte, endByte)` pairs.
The call returns the pair count, zero for unchanged poses or `-1` without
writing on invalid input or insufficient space.

Each KGPU write costs 24 command bytes. The helper includes a single
unchanged row between edits in the same write. It skips up to three of
the largest gaps of two or more unchanged rows, preferring earlier gaps
on ties. Reserve 24 bytes per span in `GpuBeginFrameV2` and pass each
span's start offset and `current[start..end]` to `GpuOpWriteBuffer`.
Retain the new poses only after submission succeeds.

### Select demo modes in a browser

The one-byte inputs select scenes generated by Kuda. To send your own
KSCN packet, start a fresh player and call `scene.frame(packet)`.

```js
import {createScene} from "./scene.js";
import {createSelenaScene} from "./scene.mjs";

const plan = await (await fetch("./plan.json")).json();
const scene = await createSelenaScene(createScene, plan, {
  canvas: document.querySelector("canvas"),
});
await scene.frame(Uint8Array.of(0));  // shared tint
await scene.frame(Uint8Array.of(1));  // split tints
await scene.frame(Uint8Array.of(64)); // 64 objects, shared tint
await scene.frame(Uint8Array.of(65)); // eight rows
await scene.frame(Uint8Array.of(66)); // alternating tints, 64 ordered draws
await scene.frame(Uint8Array.of(67)); // same grid, two draws of 32 instances
await scene.frame(Uint8Array.of(68)); // 16 stacks, 64 ordered draws
await scene.frame(Uint8Array.of(69)); // same stacks, four draws of 16 instances
await scene.frame(Uint8Array.of(70)); // all 64 poses
await scene.frame(Uint8Array.of(71)); // one changed pose
await scene.frame(Uint8Array.of(72)); // camera pan
await scene.frame(Uint8Array.of(73)); // tint change
scene.close();
```

### Opt into batching with screen bounds

Supply one conservative screen-space box per object in snapshot order.
Each box contains four finite floats `[minX, minY, maxX, maxY]` covering
every pixel the object can affect after projection. Recompute the boxes
when the camera or geometry moves. Touching edges and corners count as
overlap. Kuda preserves the order of every overlapping pair. Use this
only when the shader is independent of the instance index and reordering
disjoint objects cannot change the result.

In Kuda, call `BatchWithBounds(state, snapshot, bounds, out)` directly in
the [producer](../examples/kuda/scene/batch.kd). To send the same packet as
JavaScript, call `std.selena.PackSceneBounds(dst, snapshot, bounds)`. It
writes `SBOX`, the intact KSCN snapshot including its CRC, then the bounds
as little-endian floats. Supply a separate `dst` with at least
`4 + snapshot.len + 16 * count` bytes. It returns bytes written or zero
on invalid shape, bounds or capacity.

In the browser, start a fresh player. Pass the KSCN snapshot as a
`Uint8Array` and all boxes as one `Float32Array` of length `4 * count`.

```js
import {withSceneBounds} from "./scene.mjs";
await scene.frame(withSceneBounds(snapshot, bounds));
```

### Choose a material order

The [standard library](../adapter/kuda/stdlib/selena.kd) compares the first
`keyBytes` bytes of each record at intervals of `stride` bytes. For keys
A, A, B, B, A, choose the operation that fits your draw order.

- `std.selena.MaterialRuns(starts, records, count, stride, keyBytes)`
  returns three adjacent runs and writes offsets `[0, 2, 4, 5]`. Give
  `starts` at least `count + 1` entries.
- `std.selena.MaterialGroups(order, slots, records, count, stride, keyBytes)`
  returns two groups. `slots` assigns each object a group in order of first
  appearance, `[0, 0, 1, 1, 0]`. `order` lists original indices by group,
  `[0, 1, 4, 2, 3]`. Supply separate output buffers of at least `count`
  entries each for up to 64 objects.
- `std.selena.MaterialOrder(order, slots, bounds)` takes one slot per
  object from `MaterialGroups`. An object is ready once all earlier
  objects it overlaps have drawn. Kuda chooses the first ready object
  with the previous tint if possible, otherwise the first ready object.
  It keeps the original order unless reordering saves draws and returns
  the resulting run count.

All three calls return zero without writing on invalid input. Use `slots`
alone to share bindings while preserving draw order. Use the full grouping
from `MaterialGroups` when reordering is safe, as in the disjoint grid.

Once `serve.kd` has built `dist/scene`, check packet handling, draw ranges,
material reuse and sparse uploads without a browser. The verifier compares
KGPU frames from full snapshots and mixed edits byte for byte.

```sh
node examples/kuda/scene/verify.mjs dist/scene/scene.wasm dist/scene/plan.json
```

## Share data between compute and rendering

[Pulse](../examples/kuda/pulse.sel) changes an instance color in a compute
kernel. A vertex shader reads the same 16 bytes on the GPU. The [Kuda stream encoder](../examples/kuda/stream/stream.kd)
translates the same commands used for native readback into KGPU v2. ScenePaint,
Pulse and Cull all use Kuda's WebGPU player. The first frame creates resources
and binds the compiled shaders. Later frames reuse those handles.

Stop the scene preview and start [Pulse](../examples/kuda/app/main.kd).

```sh
kuda run serve.kd -- pulse
```

Kuda builds the shader package and application if missing. Visit
[the app](http://127.0.0.1:8000/app/) and click **Next frame**.
The application appends another dispatch after the draw, advancing the
simulation twice per click. These three passes share a command encoder and
one queue submission. A warm Pulse frame takes 464 bytes.

### KGPU commands in the integrated compiler

The [bootstrap](../adapter/kuda/bootstrap/gpu.kd) extends `std.scene3d` and the
matching browser player together. Pass IDs increase from one across both kinds
of pass. End each pass with `GpuOpEndPass` before beginning the next one.
Buffer offsets below count bytes and must be multiples of four.

| Kuda call | Opcode | Payload after the record header |
|---|---:|---|
| `GpuResComputePipeline` | 18 | Handle, kind 1, shader handle, compute descriptor ID |
| `GpuOpBeginComputePass` | 38 | Pass ID |
| `GpuOpDispatch` | 39 | Three workgroup counts |
| `GpuOpDrawIndirect` | 43 | Argument buffer handle and offset |
| `GpuOpDrawIndexedIndirect` | 44 | Argument buffer handle and offset |
| `GpuOpDispatchIndirect` | 45 | Argument buffer handle and offset |
| `GpuOpCopyBufferToTexture` | 50 | Buffer handle, texture handle, bytes per row, width and height |

Place the copy between passes. It reads from buffer offset zero into the
origin of a single-sample texture. Supported formats are `rgba8unorm`
(1), `rgba8unorm-srgb` (8), `rgba16float` (3) and `rgba32float` (10). Give the
source `COPY_SRC` usage and the destination `COPY_DST` usage. Round the
row pitch up to a multiple of 256 bytes. The last row only needs
`width × bytesPerTexel` bytes (4, 4, 8 or 16 bytes per texel). The player checks handles, usage, extents and buffer
bounds before it creates resources or writes to the queue.

The integrated CLI includes `kgpu.mjs` in `kuda selena --web` packages. Register
`gpuComputePipelines[id]` as a descriptor factory taking the GPU device and
shader module. The [browser adapter](../adapter/kuda/device.mjs) derives
those factories and the render layout from the plan. WebGPU validates usage,
binding compatibility and buffer bounds. The integrated decoder checks pass
order, record sizes and indirect offset alignment before replay.

## Cull instances on the GPU

Stop the previous preview and run the [culling example](../examples/kuda/cull.sel).

```sh
kuda run serve.kd -- cull
```

Open [the grid](http://127.0.0.1:8000/) in a WebGPU browser. The 32 × 32
grid has 1,024 candidates. Set the visible square to an even width from
0 to 32. A width of 16 draws 256 triangles. To build the example and
check its HTTP responses on a temporary port, run
`kuda run serve.kd -- cull check`.

The [Kuda app](../examples/kuda/culling/main.kd) packs each camera change
with `std.selena.PackFrustum(dst, 0, clip)`. Supply a column-major 4 × 4
view-projection matrix with WebGPU depth from zero to one. Reserve 96
bytes at a 16-byte-aligned offset. The six inward-facing planes have
unit normals and follow left, right, top, bottom, near and far order.
A nonfinite matrix or a degenerate plane fails without changing the buffer.

Select **Teal then orange** or **Orange then teal** under **Draw order**.
Each pair of overlapping triangles spans eight workgroups. Both layers
pass the visibility test, and the last triangle in each pair covers the
first. The counter includes both triangles.

Kuda records three commands for 1–1,024 candidates.

1. `classify` tests each bounding sphere against the six planes. A
   parallel prefix sum gives each visible row its rank in a block of 64.
2. `scatter` adds the counts of all preceding blocks to each rank. It
   copies the surviving rows in input order and writes all four draw
   arguments, including a zero instance count when nothing survives.
3. `drawIndirect` consumes the count at byte offset zero of the argument
   buffer. Only the on-screen counter needs a four-byte readback after
   submission.

Use `std.selena.DispatchGrid` for the first command and
`std.selena.DispatchGridDrawIndirect` for the last two. Bind `candidates`
and `instances` as equally sized storage buffers with one 16-byte
`(x, y, z, radius)` row per candidate. Give `instances` vertex usage too.
Allocate `ArgumentBytes()` bytes for `args` with storage and indirect
usage. The 4,176 bytes hold a 16-byte indirect record, 16 block totals
and 1,024 local ranks. The same buffers can serve consecutive frames. Kuda sends a 576-byte
KGPU frame when the camera changes. Of that, 96 bytes hold the new planes.
Only a layout change resends the candidate rows.

## Record a native KGPU stream

```sh
bin/kuda selena --stream --native examples/kuda/lantern dist/recorder
kuda run adapter/kuda/native/replay -- lantern dist/native
kuda run adapter/kuda/native/replay -- --trace dist/native dist/repeated
```

The first command builds a native executable named `producer`. The
second builds and runs the complete offscreen example. The third
replays the capture. See the [native guide](../adapter/kuda/native/README.md)
for Linux dependencies, file formats, supported commands and limits.

Name the Kuda functions behind the three exports `Plan`, `Format` and
`SceneFrame`. The [native entry point](../adapter/kuda/capture.kd) calls
them directly. To record without a graphics driver, run the generated
`producer` in a fresh directory with the path to a packet file as its
only argument. It writes `pipelines.bin` and streams frames to stdout.
Redirect them with `./producer inputs.bin > frames.bin` in the fresh directory. Keep the
packets alongside them as `inputs.bin` for playback.

## Check native Vulkan and Metal output

On a little-endian Linux host with a C compiler for the Vulkan binding, headers and loader, a Vulkan
1.1 device, `naga` and `spirv-val`, run the examples offscreen.

```sh
kuda run adapter/kuda/native/check.kd -- vulkan
```

On an Apple Silicon Mac with Apple's command-line tools, run the same examples.

```sh
kuda run adapter/kuda/native/check.kd -- metal
```

The [native tests](../adapter/kuda/native/README.md) compile all three Kuda
applications to native executables. Vulkan and Metal replay 14 ScenePaint
frames. They check the two-triangle scene and compare every RGBA byte at
two matching ticks for each pair of grid, stack and pose update modes.
They also check Pulse and five indirect culling frames in a 64 × 64 framebuffer.
Vulkan uses validated SPIR-V translated from WGSL. Metal compiles the
emitted Metal source on the device.
The two hosts handle the commands and buffer layouts of these examples.
They have no window system or general scene loader.

## Check browser output

Build [the native capture](#record-a-native-kgpu-stream) first. Compare
the WASM and native commands using Node, then compare first and last
pixels and every indirect instance count in a WebGPU browser. For the
browser command set `GPU_CHROME_ENDPOINT` to Chrome's DevTools WebSocket.

```sh
bin/kuda build examples/kuda/lantern/scene.sel -o dist/lantern-web
node adapter/kuda/testdata/gpucheck/compare.mjs dist/lantern-web dist/native
node adapter/kuda/testdata/gpucheck/run.mjs --replay dist/lantern-web dist/native
```

Each frame must match byte for byte. Pixel comparisons allow small
differences between GPU implementations. The mean absolute RGB error
must be at most 0.25 on the 0–255 scale, with at most 0.1% of RGB channel
values differing by more than 8. Alpha and indirect counts must match.

Build the standalone command first. Check the producer and the generated
player with a simulated WebGPU device.

```sh
kuda run adapter/kuda/testdata/gpucheck/build.kd -- dist/gpu
node adapter/kuda/testdata/gpucheck/stream.mjs dist/gpu/tide
```

With a WebGPU-enabled Chrome debugging session in `GPU_CHROME_ENDPOINT`,
run the two hardware checks.

```sh
node adapter/kuda/testdata/gpucheck/run.mjs --mixed dist/gpu/ripple
node adapter/kuda/testdata/gpucheck/run.mjs --mixed dist/gpu/tide
```

The first compares 13,832 values against the Kuda CPU reference on a
19 × 13 grid. The second checks the mosaic colors, pointer response
and wave propagation after the HDR post pass. Use `--compile-only plans.json`
with a JSON array of generated plans to validate pipelines without a
specific draw fixture.

The WebGPU test checks draw calls, tint reuse and pose writes, then compares
every pixel at matching animation ticks for all three pairs. After building
ScenePaint, Pulse and the culling example with `serve.kd`, set
`GPU_CHROME_ENDPOINT` to the DevTools WebSocket URL of a local Chrome
instance with WebGPU enabled. Use Node 22 or later with built-in WebSocket
support.

```sh
node adapter/kuda/testdata/gpucheck/run.mjs --scene dist/scene --cull examples/kuda
kuda selena --web examples/kuda/opal.sel dist/opal-check
kuda build --target=wasm32 -o dist/opal-check/producer.wasm examples/kuda/opal
cp examples/kuda/opal/app.mjs dist/opal-check/
cp adapter/kuda/testdata/gpucheck/opal.mjs dist/opal-check/mixed.mjs
node adapter/kuda/testdata/gpucheck/run.mjs --mixed dist/opal-check
```

The Opal probe compares coverage with the light on either side, then checks that a full light cycle reproduces every pixel.
`--cull examples/kuda` checks the indirect arguments, compacted rows and
rendered pixels for all 17 grid widths, both layer orders and a separate
fixture that tests each plane.

To check all 256 mesh positions before and after a visibility edit, run
the same browser probe with the capacity fixture.

```sh
kuda web-build --scene3d adapter/kuda/testdata/capacity -o dist/capacity
kuda build --target=wasm32 -o dist/capacity/producer.wasm adapter/kuda/testdata/capacity
cp adapter/kuda/testdata/capacity/mixed.mjs dist/capacity/
node adapter/kuda/testdata/gpucheck/run.mjs --mixed dist/capacity
```

## Choose an output

These commands describe single materials. A [render graph](#compile-a-render-graph)
uses the same entry commands to check, preview or build the whole scene.

| Command | Result |
|---|---|
| `kuda run scene.sel` | Build a temporary Scene3D preview and serve it on loopback |
| `kuda check scene.sel` | Check both stages and their resource bindings in memory |
| `kuda build scene.sel` | Write a Kuda package to `scene.kuda/` |
| `kuda build --target=wasm32 -o scene.wasm scene.sel` | Produce a freestanding WASM module with the plan, defaults and command encoder |
| `kuda shader -web -o out scene.sel` | Write the package, WASM and browser modules |
| `kuda shader -scene -web -o out scene.sel` | Build a runnable Scene3D app for a compatible pose and tint material |

Select one material per render package. A compute block may precede the
materials or stand alone in a compute package.
Choose a new output directory for each build. The Kuda package contains
`kuda.toml`, `pipeline.kd`, shader sources and `plan.json`. Keep these
files together when compiling. For browser deployments, ship the generated
WASM and browser modules along with your app's GPU resources.

## Author a shared buffer

```sel
compute {
    @group(0) @binding(0) storage read_write instances: []vec4;

    @workgroup(64) kernel advance(gid: global_invocation_id) {
        let i = gid.x;
        if i >= arrayLength(&instances) { return; }
        let previous = instances[i];
        instances[i] = vec4(previous.y, previous.z, previous.x, 1.0);
    }
}
```

Pair this block with a material declaring `instance tint : vec4` as in
[Pulse](../examples/kuda/pulse.sel). The host binds a single buffer called
`instances` with `STORAGE | VERTEX` usage. Add `COPY_DST` to initialize it
from the CPU. For this shared layout, keep one
`vec4` instance field per row. Group and binding numbers are local to each
stage. Give compute uniforms distinct names from the render block `uniforms`.

## Import the package in Kuda

Add a local dependency in the application's `kuda.toml`.

```toml
[dependencies]
selena = { path = "../pulse" }
```

```kuda
pkg demo

import selena as pulse
import std.selena as commands

func Record(mut dst: []mut u8, count: u32) -> usize {
    return commands.DispatchGridDraw(dst, 0, 0, count, 1, 1, 64, 1, 1, 3, count, false)
}
```

For this shader, `pulse.Frame(dst, count, 1, 1, 3, count)` generates the same
dispatch and draw using workgroup dimensions from the source. Allocate at
least `pulse.FrameBytes` bytes. Grid dimensions count invocations. The encoder
rounds up, so guard the last workgroup in the kernel. The default frame
dispatches every kernel once in declaration order using the same grid, then
draws if the plan has a render stage. Use custom commands for different grids,
indexed geometry or indirect dispatch.

The [standard library](../adapter/kuda/stdlib/selena.kd) writes 20 bytes per
command. `Dispatch` and `DispatchBatch` take workgroup counts. `DispatchGrid`
takes invocation counts and local dimensions. `DispatchGridDrawIndirect`
adds a draw at a four-byte-aligned offset in the argument buffer.
`DispatchDrawIndirect` takes offsets for both dispatch and draw.
Calls return the next byte offset or zero on failure.
`PackF32`, `PackVec4`, `PackMat3` and the other packers
validate inputs before writing. Matrices are column-major with 16-byte
columns. Call the generated `Defaults(dst)` to initialize the uniform block,
then use the offsets in the descriptor to write matrices and edits.

## Record a frame on WebGPU

The following host code uses the generated Pulse package. Supply a canvas
with a configured WebGPU context on the same device and a fresh color view
for each draw.

```js
import {createDevicePipeline, loadSelena, requiredFeatures, requiredLimits} from "./pulse/selena.mjs";

const shader = await loadSelena();
const adapter = await navigator.gpu.requestAdapter();
if (!adapter) throw new Error("WebGPU unavailable");
const device = await adapter.requestDevice({
  requiredFeatures: requiredFeatures(shader.plan),
  requiredLimits: requiredLimits(shader.plan),
});
const format = navigator.gpu.getPreferredCanvasFormat();
const context = document.querySelector("canvas").getContext("webgpu");
context.configure({device, format});
const pipeline = await createDevicePipeline(device, shader.plan, {format});
const instances = device.createBuffer({
  size: 16, usage: GPUBufferUsage.STORAGE | GPUBufferUsage.VERTEX | GPUBufferUsage.COPY_DST,
});
const uniforms = device.createBuffer({
  size: shader.defaults.length, usage: GPUBufferUsage.UNIFORM | GPUBufferUsage.COPY_DST,
});
device.queue.writeBuffer(instances, 0, new Float32Array([0, 1, 0, 1]));
device.queue.writeBuffer(uniforms, 0, shader.defaults);
const {record} = await pipeline.prepare(shader.frame(), {instances, uniforms});

function draw() {
  const encoder = device.createCommandEncoder();
  record(encoder, {colorAttachments: [{
    view: context.getCurrentTexture().createView(),
    clearValue: [0, 0, 0, 1], loadOp: "clear", storeOp: "store",
  }]});
  device.queue.submit([encoder.finish()]);
}
draw();
```

Use `requiredLimits(...plans)` before requesting a device. It takes the maximum
binding count across passes. For example, `strain_wrinkle` and
`dat_truncate_and_update` each need ten storage buffers per stage. Check the
adapter's limits when choosing a fallback. A prepared batch captures resource
identities, counts and command order. Update buffer contents in place or prepare
again when those inputs change. Use `await pipeline.encode(encoder, commands,
resources, pass)` for varying commands with per-call validation. The application
owns error scopes around recording and submission, resource lifetimes and
device recovery.

For a device you already have, `createSelena(device, {format})` loads the
module and creates the pipelines together. `kgpuPipeline(plan)` provides a
render descriptor callback for KGPU v2. The compute and mixed paths use
Selena's WebGPU command stream.
