# selena

Selena is Kuda’s shader language. Write materials and compute
kernels in the same `.sel` file. Selena checks their interfaces and emits GPU
shaders, typed host bindings and a plan for dispatching kernels and drawing.

## Sculpt with Kuda code

Edit [`Shape`](examples/kuda/sculpt/edits/shape.kd) to pick a triangle, paint
a mask, apply a brush or fit visible points to measured depths. Both the
standalone mesh tool and the Selena example call this Kuda function.

```sh
kuda run examples/kuda/portrait -- dist/base-mesh --base --ply
kuda run examples/kuda/sculpt -- dist/base-mesh/portrait.ply --dry-run
kuda run examples/kuda/sculpt -- dist/base-mesh/portrait.ply dist/sculpt --exr=2048
kuda run examples/kuda/portrait -- dist/edited --sculpt --ply --animate --usd
```

The [sculpting guide](docs/kuda.md#sculpt-with-kuda-code) covers per-vertex
displacements, brush controls, numerical checks and the OpenEXR channels.

## Sculpt and pose a face

Use [local fields and material functions](docs/kuda.md#shape-a-surface-in-selena)
to edit a surface, move its normals and control how it reflects light.
In [the portrait example](docs/kuda.md#sculpt-and-pose-a-face), this command
moves a chin vertex down 32 pixels in the neutral front view and sets the
skin roughness to 0.49.

```sh
kuda run examples/kuda/portrait -- dist/liora --animate --usd \
  --pin-px=512,766,512,798,310,210,205 --dermis=0.45,0.192,0.098,0.49
```

The self-hosted Kuda compiler writes an animated GLB, USDA layer, USDZ
package and vertex measurements. It also compiles the Selena passes to
WGSL and Metal. [Run the GPU preview](docs/kuda.md#preview-the-live-shaders)
to see how the skin, eyes and hair respond to light as the mesh moves.

## Compose a scene with Kuda

Kuda’s built-in `std.scene` layers placement, finish and physics edits over
shared assets. Generate [two hubs](docs/kuda.md#compose-a-scene-for-rendering-and-physics)
from one definition. Changing the right bore updates its mesh, mass and
inertia. The left hub keeps its original geometry.

```sh
kuda run examples/kuda/turntable -- assembly dist/paired-hubs --bore-um=36000
```

Use the standalone compiler with `std.scene` and `std.selena` for export.
The [integrated SDK](docs/kuda.md#build-the-compiler) opens the GPU preview
with `bin/kuda run dist/paired-hubs/scene.sel`.

## Shape a part or animate a crowd

With the [integrated SDK](docs/kuda.md#build-the-compiler), export a grooved
hub, open its inspection view or run the crowd example from this checkout.

```sh
bin/kuda run examples/kuda/turntable -- hub dist/hub --stl
bin/kuda run dist/hub/scene.sel
bin/kuda run examples/kuda/procession/scene.sel
```

[Turntable](docs/kuda.md#generate-a-part-inspect-it-and-export-it) takes
micrometre dimensions and returns mesh counts, fit bounds, volume, centroid
and inertia. It also makes a fluted grip with up to 1,966,080 triangles.
[Procession](docs/kuda.md#animate-a-crowd-on-the-gpu) simulates 65,536
runners, blending idle, walk and run motion on the GPU. Nearby runners
use skinned meshes and distant runners use animated silhouettes.

## Orbit the Meridian airship

From the checkout with the [integrated Kuda compiler](docs/kuda.md#build-the-compiler), run

```sh
bin/kuda run examples/kuda/meridian/scene.sel
```

Open [Meridian](http://127.0.0.1:8000/) in a WebGPU browser. Drag or use the
arrow keys to orbit a 4,504-triangle airship. Watch the light move across
the brass ribs, lacquer and linen as the rest of the fleet comes into view.

Kuda [imports the glTF scene](docs/kuda.md#import-a-static-gltf-model) at
build time. The [producer](examples/kuda/meridian/main.kd) uploads the
mesh, two PNG maps and 64 poses once. The [hull shader](examples/kuda/meridian/hull.sel)
tests each ship against the camera frustum and selects a
[level of detail](docs/kuda.md#choose-mesh-detail-on-the-gpu) from its
projected size. Near ships use 4,504 triangles, medium ships use 1,406
and distant ships use 494. The three draws share one vertex buffer and
one material table. Ships [fade between levels](docs/kuda.md#fade-between-detail-levels)
over eight frames. The GPU remembers the previous level to prevent
flicker near a cutoff.

For an imported model, write `let extra = @mesh_lod(3)` in the Kuda
producer to [generate two smaller meshes at build time](docs/kuda.md#generate-mesh-levels-at-build-time).
Meridian keeps its hand-authored levels by default.

Orbit past the central airship and its two flanking carriers to reveal
three flights of escorts. Kuda estimates how much the ships overlap in
the current view. It can skip the depth passes or draw up to three
occluders in one call. The GPU builds a
[depth pyramid](docs/kuda.md#cull-hidden-meshes-with-hierarchical-z),
advances the fades of hidden ships and writes the three indirect counts
without sending visibility back to the CPU.

The [render graph](examples/kuda/meridian/scene.sel) selects shadow casters
from the sun’s viewpoint once and keeps the shadow map and HDR sky.
Each later frame uploads only 80 bytes of camera data.
Use [Vulkan GPU timings](adapter/kuda/native/README.md#measure-gpu-time-and-calibrate-occlusion)
to find out whether skipping color draws saves time on your device and
build a copy of Meridian with a measured limit on occluders.

Check the [graph](docs/kuda.md#compile-a-render-graph), shader bindings
and memory budget without opening a browser or a GPU device.

```sh
bin/kuda check examples/kuda/meridian/scene.sel
```

To inspect the GPU code that builds the pyramid and selects the detail level, run

```sh
bin/kuda selena --wgsl --compute examples/kuda/meridian/occluder.sel
bin/kuda selena --wgsl --compute examples/kuda/meridian/hull.sel
```

### Fly through a fleet of 1,024 ships

Generate the larger scene in a fresh directory and open its preview.

```sh
bin/kuda run examples/kuda/meridian/fleet -- dist/fleet
bin/kuda run dist/fleet/scene.sel
```

Kuda divides the three detail levels into 64 [meshlets](docs/kuda.md#cull-meshlets-across-a-large-fleet).
Each meshlet covers a range of triangles with its own bounding sphere.
The GPU can skip a hidden part of a hull while drawing the rest. The
[compute shader](examples/kuda/meridian/meshlets.sel) writes the surviving
poses directly into the indexed indirect draw buffers.

Append `--auto` to the first command to generate the lower detail levels
from the glTF mesh. Use [native replay](adapter/kuda/native/README.md#check-meshlet-culling)
to compare the rendered pixels, count saved triangles and calibrate
the depth passes for your GPU.

### Traverse 32,768 ships on the GPU

```sh
bin/kuda run examples/kuda/meridian/fleet -- dist/spatial --spatial
bin/kuda run dist/spatial/scene.sel
```

The GPU skips flights outside the camera view, selects detail per ship
and rejects groups of triangles that face away from the camera. The
[spatial meshlet example](docs/kuda.md#traverse-a-scene-and-reject-back-facing-meshlets)
uses the same adaptive depth passes and keeps the shadow view independent.
Append `--auto` after `--spatial` to simplify the model at build time.

### Animate 100,352 ships on the GPU

```sh
bin/kuda run examples/kuda/meridian/fleet -- dist/motion --motion
bin/kuda run dist/motion/scene.sel
```

The first frame draws the coarse hull. Kuda streams finer triangles
while [Selena moves the ships and refits their bounds](docs/kuda.md#animate-and-refit-a-moving-fleet).
After the final upload, each frame sends just 96 bytes of camera and
animation data. Append `--auto` after `--motion` to generate the detail
levels from the glTF mesh. Use [native replay](adapter/kuda/native/README.md#check-the-moving-fleet)
to compare the moving fleet with a frozen one.

### Watch a million ships in motion

```sh
bin/kuda run examples/kuda/meridian/fleet -- dist/million --million
bin/kuda run dist/million/scene.sel
```

Drag to orbit **1,048,576 moving ships**. The GPU draws 100,352 near
ships as meshes. The other 948,224 start as camera-facing silhouettes.
As they grow on screen, up to 4,096 at a time can fade into meshes.

The [geometry cache](docs/kuda.md#page-geometry-for-a-million-ships)
keeps the coarse hull available and reloads fine detail as you turn.
Append `--auto` after `--million` to generate the detail levels. The
[native replays](adapter/kuda/native/README.md#force-geometry-eviction)
test what happens when the cache shrinks or every mesh slot fills.

### Fly 16 aircraft types with one geometry heap

```sh
bin/kuda run examples/kuda/meridian/fleet -- dist/convoy --convoy
bin/kuda run dist/convoy/scene.sel
```

Orbit the airship and its 15 escorts, including a triplane, a flying
boat and a solar surveyor. The convoy animates 1,048,576 ships on a
[60 Hz simulation clock](docs/kuda.md#advance-a-simulation-at-a-fixed-rate).
Drag to change the camera, or pause to inspect the formation.

A [Selena compute shader](examples/kuda/meridian/fleet/convoy/request.sel)
keeps a coarse mesh for each aircraft and chooses which of 32 middle and
fine pages to load. It reserves space for visible detail first. When a
ship grows on screen, the GPU can request its middle mesh early.

The [400 KiB geometry budget](docs/kuda.md#share-a-geometry-heap-across-aircraft)
includes a 180 KiB heap. WebGPU serves pages from the browser bundle.
[Native Vulkan](adapter/kuda/native/README.md#check-the-shared-geometry-cache)
keeps up to three frames in flight while two Kuda workers read pages
from disk. Either worker can deliver first.

## Try Solstice

```sh
bin/kuda run examples/kuda/solstice/scene.sel
```

Open [Solstice](http://127.0.0.1:8000/) in a WebGPU browser. Drag across
the observatory to orbit the camera and move the sun. The [Kuda scene](examples/kuda/solstice/main.kd)
draws one indexed mesh from the sun and again from a perspective camera.
Selena's [`sampleShadow`](docs/kuda.md#filter-a-shadow-map) filters the
depth map to shade the rings, stone arches and dial.

From WSL on an x64 PC, run the same scene on a Windows Vulkan driver with
the [native playback tools](adapter/kuda/native/README.md#run-on-a-windows-gpu-from-wsl).
Choose a fresh output directory and open `first.png` or `last.png`.

```sh
kuda run adapter/kuda/native/replay -- --windows solstice dist/solstice --size=896
```

## Try Lantern

```sh
bin/kuda run examples/kuda/lantern/scene.sel
```

Open [Lantern](http://127.0.0.1:8000/) in a WebGPU browser. Drag to move
the light, or focus the dial and use the arrow keys. **Reset light** puts
the light back in orbit.

Lantern’s [render graph](examples/kuda/lantern/scene.sel) connects a
[compute kernel](examples/kuda/lantern/geometry.sel) to three render passes.
The kernel groups visible orbs and shadow casters into brass and ceramic
batches on the GPU. The shadow and geometry passes share the same two
indirect draw records. A final
[lighting pass](examples/kuda/lantern/lighting.sel) reads color, metalness,
normals and the shadow mask. After setup, [Kuda](examples/kuda/lantern/main.kd)
uploads one 16-byte light update per frame.

See [compute and indirect draws](docs/kuda.md#batch-materials-and-light-them-in-a-later-pass)
to check the graph, build a web bundle or change the orbit data.

On Linux with the [Vulkan prerequisites](adapter/kuda/native/README.md),
render the same scene without a browser and open `dist/lantern/last.png`.

```sh
kuda run adapter/kuda/native/replay -- lantern dist/lantern --size=896
```

## Try Tideglass

From the checkout root with Kuda 0.13, run

```sh
kuda run serve.kd -- tide
```

Open [Tideglass](http://127.0.0.1:8000/) in a WebGPU browser and drag across
the mosaic. [Kuda](examples/kuda/tideglass/main.kd) records one GPU command
stream per frame. It allocates the buffers and textures on the first frame,
then reuses them across three Selena passes.

1. [Ripple](examples/kuda/tideglass/step.sel) advances 65,536 water cells on the GPU.
2. [Tideglass](examples/kuda/tideglass/water.sel) refracts the compass and writes separate HDR color and highlight textures.
3. [Develop](examples/kuda/tideglass/finish.sel) adds bloom, tone maps and converts to display color.

The standalone compiler and native shader packages work without Go or
JavaScript on the host. A browser still needs JavaScript to reach WebGPU,
the canvas and pointer events. The GPU keeps the water state between frames.
Each later frame carries 592 bytes of commands and data, including one
16-byte brush update.

## Build a standalone Selena compiler

```sh
kuda run adapter/kuda/standalone/main.kd -- bin/selena
bin/selena --check examples/scene-lit.sel
bin/selena --material Tinted testdata/conformance/extends.sel dist/tinted
bin/selena --stream examples/kuda/tideglass dist/tideglass
```

Use fresh output paths. The binary includes its assets and can compile
`.sel` files outside the checkout with no other executables on PATH.
Use `--web` for one shader or `--stream` for a multi-pass project like
Tideglass. Both commands use Kuda to build WASM.
See the [shader guide](docs/kuda.md) for the supported stages and bindings.

## Try Opal with stock Kuda

From the checkout root with Kuda 0.13, run

```sh
kuda run serve.kd -- opal
```

Open [the preview](http://127.0.0.1:8000/) in a WebGPU browser. Move the
light or press **Play**. [Opal](examples/kuda/opal.sel) combines a thin film,
clearcoat and gold veins on a [Kuda mesh](examples/kuda/opal/main.kd).
Only the 16-byte light vector crosses to the GPU on each update.

The [standalone compiler](adapter/kuda/compiler/) is written in Kuda.
It emits WGSL, Metal and Kuda packages without linking the Go shader
compiler or GoSX. [Compile a material](docs/kuda.md#compile-with-stock-kuda)
or run `kuda run serve.kd -- opal check` for a loopback test.

## Render a Selena scene with Kuda

[Build the integrated compiler](docs/kuda.md#build-the-compiler), then run
these commands from the Selena checkout.

```sh
export PATH="$PWD/bin:$PATH"
kuda run examples/kuda/studio.sel
```

Select **Split** to change the enamel tint while keeping the brass inlay.
[The material](examples/kuda/studio.sel) returns `Surface`. The Kuda compiler
adds lighting, clearcoat, tone mapping and display conversion. Use
`kuda run examples/kuda/scene.sel` for the flat-color comparison.

Open [the demo](http://127.0.0.1:8000/) in a WebGPU browser and enable
**Animate**. Under **One moving**, switch from **Full** to **Sparse**.
Only the orange triangle changes size. After setup, updating its 16-byte
pose cuts each KGPU frame from 1,424 to 416 bytes with the same three draws.

Under **Edit only**, try **Camera** to pan the grid or **Tint** to change
the orange triangle's color. Both reuse all 64 poses. A Kuda app can send
[camera, transform and tint edits](docs/kuda.md#send-camera-transform-and-tint-edits)
in one packet after a full snapshot in object order.

In **Grid**, switch from **Alternating** to **Grouped** to cut 64 draws to
two. In **Stacks**, switch from **Ordered** to **Batched** to cut 64 draws
to four while keeping each stack's layers in order. The
[Kuda scene](examples/kuda/scene/batch.kd) uses `std.selena` to group tints
and [update changed poses](docs/kuda.md#update-only-changed-poses).
It sends the [Selena material](examples/kuda/scene.sel) to Kuda's GPU
runtime through `std.scene3d`.

Each run builds in a temporary directory and serves until you press Ctrl+C.
Use `kuda run examples/kuda/scene.sel -- check` for a one-shot HTTP check
on a temporary port.

To try [GPU culling](docs/kuda.md#cull-instances-on-the-gpu), stop the
scene preview and run `kuda run serve.kd -- cull`. The GPU
selects visible triangles from a 32 × 32 grid and supplies their count
to an indirect draw. Switch **Draw order** between **Teal then orange**
and **Orange then teal** to see how Selena preserves overlapping layers.
The same Kuda app runs in the native Vulkan and Metal checks.

The [Kuda shader guide](docs/kuda.md) also covers setup, the scene format,
[native Vulkan and Metal checks](adapter/kuda/native/README.md) and the
[Pulse example](examples/kuda/pulse.sel), which updates colors in a compute
kernel and draws directly from the same GPU buffer.

The optional integrated build adds `std.scene3d`, `std.selena` and shader
commands to Kuda 0.12.0. Building that Kuda CLI from source uses its Go
bootstrap. See [Contributing](CONTRIBUTING.md) for Kuda checks and the
[legacy reference](docs/legacy-go.md) for older Go applications.
