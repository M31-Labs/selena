# Native KGPU playback

From the Selena checkout on little-endian Linux, use the
[integrated CLI](../../../docs/kuda.md#build-the-compiler) or run
the convoy tools with Kuda 0.16 or 0.17 and keep `bin/kuda` in the checkout.
The runner detects `bin/kuda` and uses it to build the scene. You can
also use Kuda 0.14 or the 0.15 self-hosted CLI with its stage 0 companion
for older scenes. The convoy needs a current integrated build for
`std.selena.AdvanceSimulation`.
Install a C compiler for the Vulkan binding, the Vulkan development headers and loader, a Vulkan 1.1 driver,
Naga and `spirv-val`. The driver needs a
graphics and compute queue and support for the image formats the project
uses. Mesa's Lavapipe works on a CPU. Choose fresh output directories.

```sh
kuda run adapter/kuda/native/replay -- meridian dist/airship
kuda run --target=native adapter/kuda/native/meridiancheck -- dist/airship
kuda run adapter/kuda/native/replay -- tide dist/waves
kuda run adapter/kuda/native/replay -- lantern dist/dial
kuda run adapter/kuda/native/lanterncheck -- dist/dial
kuda run adapter/kuda/native/replay -- solstice dist/observatory
kuda run adapter/kuda/native/solsticecheck -- dist/observatory dist/controls
```

Open `first.png` and `last.png` in each replay directory. The examples above render 33
frames at 256 × 256 with a single pointer press on frame two. The
[Lantern graph](../../../examples/kuda/lantern/scene.sel) draws brass and
ceramic batches in both the shadow and geometry passes. For the default
capture, the [Lantern check](lanterncheck/main.kd) compares all 132 indirect
counts with a CPU projection and checks both materials, shadow contrast
and motion. The [Solstice check](solsticecheck/main.kd)
replays the first frame twice. It disables writes to the shadow map and
then to the camera depth buffer, checking the effect of each on the pixels.

The recorder builds with `--target=native`. To use it separately, run
`./producer inputs.bin > frames.bin` in a fresh capture directory.
The producer writes the pipeline table to `pipelines.bin` and the command
stream to stdout. The replay command handles redirection for you.
To feed a recorded sequence of GPU replies to a feedback producer, run
`./producer inputs.bin --feedback < feedback.bin > frames.bin` with
the corresponding `scene.pages`. This uses synchronous page delivery.
For live feedback, run the [convoy example](#check-the-shared-geometry-cache).

To render another project, replace the demo name with the directory
containing its [Kuda producer and Selena shaders](../../../docs/kuda.md#build-a-multi-pass-project).
Append `--size=896` to change the square target, or pass a binary file of
input packets as the last argument. Each packet is a little-endian `u32`
side and two `f32` pointer coordinates in [0, 1]. Use x = −1 for idle.
All 1 to 256 packets must use the same side in [1, 2048].

## Check mesh culling

The [Meridian check](meridiancheck/main.kd) projects 64 bounding spheres
using the recorded light and camera matrices. It predicts which ships
are visible and their [level of detail](../../../docs/kuda.md#choose-mesh-detail-on-the-gpu).
Three indirect draws per view give 102 GPU counts across one light and
33 camera views. The checker compares every count, checks the texture
uploads and cached passes, and requires two distinct opaque images.

The camera triangle total counts both color submissions for each blending
ship. The full-detail reference counts each visible ship once.
After setup, each frame occupies 1,232 bytes with depth reduction or
928 bytes without it. Both schedules upload 80 bytes of camera data.

To check for missing pixels, use the default `dist/airship` capture above
and run both replays on the same device. Give `--control` an empty
directory. The checker copies the trace, sets the force-submit flag
and updates the frame checksum. Ships outside the frustum still reset
their history so they reenter at the same level. The `--all` check requires
all 64 ships in every view. Both comparisons should produce no output.

```sh
mkdir dist/full-trace
kuda run --target=native adapter/kuda/native/meridiancheck -- dist/airship --control dist/full-trace
kuda run adapter/kuda/native/replay -- --trace dist/full-trace dist/full
kuda run --target=native adapter/kuda/native/meridiancheck -- dist/full --all
cmp dist/airship/first.rgba dist/full/first.rgba
cmp dist/airship/last.rgba dist/full/last.rgba
```

## Check hierarchical Z

Use a matched replay to measure the color draws saved by
[hierarchical Z](../../../docs/kuda.md#cull-hidden-meshes-with-hierarchical-z).
With `--no-hiz`, the classifier still tests the frustum, selects detail
levels and advances fades. It ignores the depth result. Both runs
schedule the same depth passes. Use a fresh trace directory and the
same Vulkan device for both runs.

```sh
mkdir dist/frustum-trace
kuda run --target=native adapter/kuda/native/meridiancheck -- dist/airship --no-hiz dist/frustum-trace
kuda run adapter/kuda/native/replay -- --trace dist/frustum-trace dist/frustum
kuda run --target=native adapter/kuda/native/meridiancheck -- dist/frustum --compare-hiz dist/airship
```

The [Kuda reference](meridiancheck/occlusion.kd) rasterizes the original
mesh at pixel centers in the 4 × 4 blocks that overlap candidate bounds.
It checks the finest level directly, independently of the GPU’s coarser
levels. The checker verifies all 102 draw counts in each capture and
requires identical first and last RGBA images. It also checks that the
input packets, pipelines and frame commands match apart from the control
flag and checksum.

Read the savings as color-pass geometry. Each selected occluder adds
4,504 depth triangles. With the default camera, Meridian draws three
occluders on 31 frames and skips the prepass on two. That costs 418,872
depth triangles. Use the [calibrator](#measure-gpu-time-and-calibrate-occlusion)
to measure whether the savings pay for the depth draw and reduction.

Use `--sweep` to move away from the convoy and return to the same view.
The check requires the prepass to stop and resume, a flanking carrier
to hide ships and at least one hidden ship to reappear. It reports how
many additional ships each occluder hid, in fleet order. For a fixed
count capture, `--prefix 0` through `--prefix 3` check that every frame
used the requested number of poses from the start of the fleet.
Use `--cap N` to allow any count up to and including N.

```sh
kuda run adapter/kuda/native/replay -- --timing meridian dist/sweep --sweep
kuda run --target=native adapter/kuda/native/meridiancheck -- dist/sweep --sweep
```

To test a sphere that intersects both the near plane and the right edge,
move the final escort with `--guards`. Its first draw must survive.

```sh
mkdir dist/edge-trace
kuda run --target=native adapter/kuda/native/meridiancheck -- dist/airship --guards dist/edge-trace
kuda run adapter/kuda/native/replay -- --trace dist/edge-trace dist/edge
kuda run --target=native adapter/kuda/native/meridiancheck -- dist/edge --guards
```

## Check meshlet culling

Use `fleet` for the [1,024-ship scene](../../../docs/kuda.md#cull-meshlets-across-a-large-fleet)
with authored detail levels. Use `fleet-auto` to generate the two lower
levels from the model. Both presets build the project privately.

```sh
bin/kuda run adapter/kuda/native/replay -- --timing fleet dist/fleet-sweep --sweep
bin/kuda run --target=native adapter/kuda/native/meshletcheck -- dist/fleet-sweep --sweep
mkdir dist/fleet-trace
bin/kuda run --target=native adapter/kuda/native/meshletcheck -- dist/fleet-sweep --control dist/fleet-trace
bin/kuda run adapter/kuda/native/replay -- --timing --trace dist/fleet-trace dist/fleet-control
bin/kuda run --target=native adapter/kuda/native/meshletcheck -- dist/fleet-control --compare dist/fleet-sweep
```

The [Kuda checker](meshletcheck/main.kd) verifies the upload against the
actual indexed vertices and checks 48 shadow draws plus 64 camera draws
for each of 33 frames. It predicts exact shadow counts and exact camera
counts when the depth passes are off. With depth active it checks
conservative count bounds. The sweep must stop and resume the prepass,
then return to the starting view. At 256 pixels it must also cross an
LOD boundary.

The control negates the first meshlet radius to turn off the meshlet
tests. It keeps the same ship classifier, fades, prepass schedule,
compaction and draw layout. The comparison checks every draw count,
requires a reduction in submitted instances and triangles, and requires
byte-identical first and last RGBA images. Run both replays on the same
device. For Windows, add `--windows` before `--timing` in both.

## Check spatial traversal and normal cones

Run `spatial` for the [32,768-ship scene](../../../docs/kuda.md#traverse-a-scene-and-reject-back-facing-meshlets)
or `spatial-auto` for automatic detail levels. Choose a fresh directory
for each replay. Add `--windows` before `--timing` in both runs for Windows.

```sh
bin/kuda run adapter/kuda/native/replay -- --timing spatial dist/spatial-sweep --sweep
bin/kuda run --target=native adapter/kuda/native/meshletcheck -- dist/spatial-sweep --sweep
mkdir dist/flat-trace
bin/kuda run --target=native adapter/kuda/native/meshletcheck -- dist/spatial-sweep --flat dist/flat-trace
bin/kuda run adapter/kuda/native/replay -- --timing --trace dist/flat-trace dist/flat
bin/kuda run --target=native adapter/kuda/native/meshletcheck -- dist/flat --compare dist/spatial-sweep
```

The checker verifies parent and child bounds and checks the normal cones
against the indexed triangles. It projects all 32,768 poses independently.
Each comparison requires identical first and last images on the same GPU.

| Control flag | What changes | What to check |
|---|---|---|
| `--flat` | Keep every branch and leaf | All 1,088 indirect counts must agree. The checker estimates skipped pages on the CPU. |
| `--no-cones` | Keep back-facing meshlets | Compare submitted camera triangles. Shadow counts must agree. |
| `--control` | Disable all meshlet tests | Measure combined savings with the same tree, ship frustum tests and fades. |

## Check the moving fleet

Use `motion` for authored levels or `motion-auto` for automatic levels.
These commands replay [100,352 moving ships](../../../docs/kuda.md#animate-and-refit-a-moving-fleet)
and then freeze the ships while the camera and streaming continue.
Use fresh directories. Add `--windows` before `--timing` for Windows.

```sh
bin/kuda run adapter/kuda/native/replay -- --timing motion dist/motion-sweep --sweep
bin/kuda run --target=native adapter/kuda/native/meshletcheck -- dist/motion-sweep --sweep
mkdir dist/frozen-trace
bin/kuda run --target=native adapter/kuda/native/meshletcheck -- dist/motion-sweep --frozen dist/frozen-trace
bin/kuda run adapter/kuda/native/replay -- --timing --trace dist/frozen-trace dist/frozen
bin/kuda run --target=native adapter/kuda/native/meshletcheck -- dist/frozen --compare dist/motion-sweep
```

The checker reconstructs each completed index range and projects the
moving ships independently on the CPU. The sweep checks every phase
triple for uniqueness, movement on tick one and an exact return to
the starting position on tick 512. With depth rejection active it
checks count bounds. Otherwise it checks exact counts. The frozen run
must match the opening image and counts, change at least one later
count and produce a different final image.

Replace `--frozen` with `--flat` to bypass the hierarchy. All 660 draw
counts and both endpoint images must agree. Use `--no-cones` or
`--control` to count saved triangles. The reported number of skipped
pages is a CPU estimate.

## Force geometry eviction

Run `million` for authored levels or `million-auto` for generated levels.
Use a fresh directory for each capture. Add `--windows` before
`--timing` for Windows Vulkan.

```sh
bin/kuda run adapter/kuda/native/replay -- --timing million dist/million-sweep --sweep
bin/kuda run --target=native adapter/kuda/native/meshletcheck -- dist/million-sweep --sweep
mkdir dist/pressure-trace
bin/kuda run --target=native adapter/kuda/native/meshletcheck -- dist/million-sweep --pressure dist/pressure-trace
bin/kuda run adapter/kuda/native/replay -- --timing --trace dist/pressure-trace dist/pressure
bin/kuda run --target=native adapter/kuda/native/meshletcheck -- dist/pressure --compare dist/million-sweep
```

The [sweep checker](meshletcheck/motion.kd) reconstructs the geometry
uploads, verifies reloaded vertices byte for byte and rejects draws from
incomplete levels. The 256-pixel sweep retires and reloads 2,609 vertices
with authored levels or 1,118 with generated levels. In both runs,
37 transitions reverse toward billboards, three from fully visible meshes.

`--pressure` limits the GPU to coarse detail on ticks 8 through 11 with
the same uploads. The checker requires changed mesh counts during fallback,
unchanged billboard counts and identical first and last images. Use
`--flat` to compare all 693 indirect counts with both hierarchies disabled.

If you run the native producer directly, keep `scene.pages` in its working
directory. Kuda [reads and verifies](../../../docs/kuda.md#read-geometry-from-disk)
the requested blocks. A `--trace` replay already contains the uploads.

## Fill every promotion slot

Reuse the sweep above. This control asks every visible distant ship to
switch from a billboard to a mesh.

```sh
mkdir dist/saturate-trace
bin/kuda run --target=native adapter/kuda/native/meshletcheck -- dist/million-sweep --saturate dist/saturate-trace
bin/kuda run adapter/kuda/native/replay -- --timing --trace dist/saturate-trace dist/saturate
bin/kuda run --target=native adapter/kuda/native/meshletcheck -- dist/saturate --compare dist/million-sweep
```

The [CPU projection](meshletcheck/distant.kd) checks that all 4,096 slots
fill on every frame. Each remaining visible ship must keep its billboard.
During a fade the ship appears in both draws and counts once toward
visibility. The 33-frame sweep preserves 3,415,103 overflow billboard
instances. Across those frames, 24,547 admissions start at one-eighth
coverage after waiting seven or more frames. The images can differ
because the control changes the geometry.

## Check the shared geometry cache

Sixteen aircraft share a 180 KiB heap for 32 middle and fine meshes.
Run the 192-frame sweep, then repeat at 80 × 80 to test the pinned
coarse meshes alone.

```sh
bin/kuda run adapter/kuda/native/replay -- --timing convoy dist/convoy-sweep --sweep
bin/kuda run --target=native adapter/kuda/native/convoycheck -- dist/convoy-sweep
bin/kuda run adapter/kuda/native/replay -- convoy dist/convoy-lite --sweep=80
bin/kuda run --target=native adapter/kuda/native/convoycheck -- dist/convoy-lite --fallback
```

Graphs with `scene_feedback` run live by default. Keep `feedback.size`,
`async.pages` and `scene.pages` beside the native producer. The
[Kuda runner](replay/live.kd) holds one Vulkan device open for the capture.

1. The producer appends a frame. Kuda checks its checksum, resources
   and commands, retaining the bindings and index ranges from earlier
   frames. It compiles any new shaders before sending the frame to Vulkan.
2. Vulkan can submit three frames before returning the oldest 64-byte
   reply. Each frame has its own fence, command buffer, timestamp range
   and readbacks. The player checks the oldest fence before recycling
   its slot. It waits only if the slot is busy or while draining at the
   end of the capture. Kuda consumes the replies in order. Frame four
   uses feedback from frame one. A missing or partial reply fails the
   capture, even when the whole run has fewer than three frames.
3. The GPU ranks missing parents before their children. It places current
   demand ahead of predicted pages in a [packed queue](../../../docs/kuda.md#send-gpu-requests-back-to-kuda).
   Two Kuda workers read and verify pages concurrently. Kuda stages one
   ready page per frame, favoring the higher priority when both finish.
   It ignores canceled reads and skips uploads still awaiting feedback.
   The GPU checks demand again before admitting a page.

The player reports the peak outstanding submissions, the number of times
a full ring needed a fence wait, and how many replies remained at end of
input. The checker prints the delay, peak queue length and number of
frames with two page requests outstanding. A long read can outlast a
camera stop. The checker requires every aircraft to reach fine detail
during the sweep.

From WSL, add `--windows` before `--timing` to run Vulkan on Windows.
The producer, validator and page workers stay on Linux. Queued GPU
timings include staged buffer updates. They exclude validation, the
return trip to Kuda and page I/O.

```sh
kuda run adapter/kuda/native/replay -- --windows --timing convoy dist/convoy-live --sweep=1024
kuda run adapter/kuda/native/convoycheck -- dist/convoy-live
```

The [checker](convoycheck/cache.kd) reconstructs allocations from the
uploads, verifies moves, evictions and every ranked GPU request, and
checks 40,128 indirect draw records. Each frame has 16 depth draws,
96 shadow batches, one billboard batch and 96 camera batches. The
sweep requires at least three models at fine detail together.
`--fallback` requires zero page uploads and only coarse mesh draws.

For a byte-for-byte comparison with Wasm, use `--sync-pages`. Vulkan
returns feedback after every frame and Kuda serves the highest-ranked
pending ticket on the same tick as the bundled producer. Use
`--trace` to reproduce which pages arrived on each frame.

```sh
bin/kuda run adapter/kuda/native/replay -- --sync-pages convoy dist/convoy-sync --sweep
bin/kuda run adapter/kuda/native/replay -- --trace dist/convoy-sweep dist/convoy-repeat
bin/kuda run adapter/kuda/native/compare -- dist/convoy-sweep dist/convoy-repeat
```

To measure prefetching, run a second sweep with prediction disabled.
Use the same resolution and `--sync-pages` for both captures. This fixes
the delivery delay at one frame. The checker requires matching inputs,
scene data, camera matrices, pipelines and demand. Each missing middle
or fine page counts once per frame of demand. A positive saving means
fewer missing page-frames. Compare the upload byte totals to see the
bandwidth cost.

```sh
bin/kuda run adapter/kuda/native/replay -- --sync-pages convoy-demand dist/convoy-demand --sweep
bin/kuda run --target=native adapter/kuda/native/convoycheck -- dist/convoy-demand --compare-prefetch dist/convoy-sync
```

To test reloading, revisit earlier camera positions as the fleet moves.
The checker requires a previously evicted model to return to the heap.

```sh
bin/kuda run adapter/kuda/native/replay -- convoy dist/convoy-return --revisit
bin/kuda run --target=native adapter/kuda/native/convoycheck -- dist/convoy-return --revisit
```

To isolate each culling test, start with the sweep above. Each control
keeps the original camera packets, page arrivals and GPU request history.

```sh
mkdir dist/convoy-no-hiz-trace dist/convoy-no-cones-trace
bin/kuda run --target=native adapter/kuda/native/convoycheck -- dist/convoy-sweep --no-hiz dist/convoy-no-hiz-trace
bin/kuda run adapter/kuda/native/replay -- --trace dist/convoy-no-hiz-trace dist/convoy-no-hiz
bin/kuda run --target=native adapter/kuda/native/convoycheck -- dist/convoy-no-hiz --compare dist/convoy-sweep
bin/kuda run --target=native adapter/kuda/native/convoycheck -- dist/convoy-sweep --no-cones dist/convoy-no-cones-trace
bin/kuda run adapter/kuda/native/replay -- --trace dist/convoy-no-cones-trace dist/convoy-no-cones
bin/kuda run --target=native adapter/kuda/native/convoycheck -- dist/convoy-no-cones --compare dist/convoy-sweep
```

Use the same device for the sweep and controls. The comparison checks
the first and last images and all feedback records byte for byte.
Counts are batch instances. A ship can contribute to both normal groups
and, during a fade, two detail levels. The two savings overlap.

The [geometry budget](../../../examples/kuda/meridian/fleet/convoy.kd)
covers 355,648 of 409,600 bytes. This includes coarse meshes, the heap,
the staging window, indices, feedback, cone cuts, relocation records,
page ranges, forecast history and both traversal directories. The graph separately budgets simulation
buffers, instance data, textures and render targets. Host memory and
the file archive are outside the GPU budget.

## Measure GPU time and calibrate occlusion

Use the integrated Kuda compiler from the repository root. These commands
run on a [Windows GPU from WSL](#run-on-a-windows-gpu-from-wsl). Omit
`--windows` for Linux Vulkan. Choose new output directories.

```sh
bin/kuda run adapter/kuda/native/replay -- --windows --timing meridian dist/timed --sweep=896
bin/kuda run adapter/kuda/native/replay -- --windows --tune meridian dist/profile --size=896
bin/kuda run dist/profile/scene/scene.sel
```

`--timing` works with any project or `--trace` capture. Kuda converts
Vulkan timestamp ticks to nanoseconds with the device's counter width
and period. It reports the first frame separately, then the median and
95th percentile of warm frames and of passes grouped by stage and pipeline
descriptor. The frame span includes barriers and the replay's indirect
count copies. It ends before image readback. It excludes CPU recording,
presentation and browser overhead. Use it to compare GPU work on the
same device. If timing is unavailable the replay still renders and
reports the reason.

`--tune` accepts `meridian`, `fleet`, `fleet-auto`, `spatial`,
`spatial-auto`, `motion`, `motion-auto`, `million` and `million-auto`. For example, to
calibrate the automatically simplified fleet on a moving camera, run

```sh
bin/kuda run adapter/kuda/native/replay -- --windows --tune fleet-auto dist/fleet-profile --sweep=896
bin/kuda run dist/fleet-profile/scene/scene.sel
```

Kuda measures the scene with zero, one, two and three occluders, then
repeats the four runs in reverse order. Zero skips both depth passes.
Each run uses the same 33 camera packets. The [Kuda tuner](replay/tune.kd)
checks the forced count on every frame, runs the relevant scene checker and compares
the input, pipeline table and both endpoint images with the zero control.
It needs 32 valid warm device timings per run. Try `--sweep` or
`--sweep=896` in place of `--size=896` to calibrate the moving camera.

The motion and million presets keep the depth pass off for the first 16 ticks.
The million presets also skip it whenever full geometry is unavailable.
The tuner checks all 32 warm samples and scores ticks 16 through 32.
The full timings remain in `timing.bin`.

A count qualifies if its median beats zero by at least 3% and its 95th
percentile rises by at most 5% in **both** rounds. The lowest combined
median wins, with ties going to the smaller count. If no count qualifies,
the cap is zero. A ninth replay checks the adaptive build's endpoints,
all indirect counts and the chosen cap on every frame.
The output contains all nine captures and a runnable `scene/` copy.
The source project stays unchanged.

The measured cap limits the [live Kuda policy](../../../examples/kuda/meridian/main.kd)
in that copy. The policy estimates overlap and mesh cost on each frame.
It needs no GPU readback and also runs on WebGPU. Timings come from the
Vulkan device and camera path you measured. Recalibrate when those change.

## Check detail and image quality

Use the same device for these runs. The `--detail` control sets both
detail cutoffs to zero. Visibility stays the same and every surviving
ship uses the original geometry.

```sh
mkdir dist/detail-trace
kuda run --target=native adapter/kuda/native/meridiancheck -- dist/airship --detail dist/detail-trace
kuda run adapter/kuda/native/replay -- --trace dist/detail-trace dist/fine
kuda run --target=native adapter/kuda/native/meridiancheck -- dist/fine --full dist/airship
```

The [image check](meridiancheck/quality.kd) requires a pixel change on
both endpoint images and an exact match in the central 96 × 56 hull
sample. Across the whole image, mean absolute RGB error may reach 0.25
on a 0–255 scale. At most one pixel in 400 may differ by more than 32
in any channel.

To test the projected size cutoffs, render the same inputs at 896 × 896.

```sh
kuda run adapter/kuda/native/replay -- meridian dist/canvas --size=896
kuda run --target=native adapter/kuda/native/meridiancheck -- dist/canvas --larger dist/airship
```

The checker projects all 33 views again and compares their GPU counts.
The frustum must contain the same ships. No ship may lose detail, and
at least one must gain detail. The check reports promotions for the
whole frustum and for ships drawn at both sizes.

## Check detail transitions

Use `--orbit` to drive a 33-frame camera drag with normal pointer packets.
This path bypasses the depth passes and requires a visible ship to blend
between levels. Use the same input packets for native Vulkan and the
WebAssembly producer.

```sh
kuda run adapter/kuda/native/replay -- meridian dist/orbit --orbit
kuda run --target=native adapter/kuda/native/meridiancheck -- dist/orbit --orbit
```

To exercise the same inputs with [automatic mesh levels](../../../docs/kuda.md#generate-mesh-levels-at-build-time),
run the following commands from the checkout. The fixture packs
Meridian's geometry into a GLB and generates a producer that uses
`@mesh_lod(3)`. It leaves the original project intact.

```sh
mkdir -p dist/automatic
kuda run --target=native adapter/kuda/testdata/meshlod.kd -- dist/automatic
kuda run adapter/kuda/native/replay -- dist/automatic dist/automatic-orbit --orbit
kuda run --target=native adapter/kuda/native/meridiancheck -- dist/automatic-orbit --orbit
```

### Inspect a half-fade

Start with a 256 × 256 `dist/airship` capture. The checker isolates one
ship, moves its projected size across both cutoffs and reverses direction
mid-fade. The scripted path also tests jitter within the 8% margin and
two departures from the frustum.

```sh
mkdir dist/jitter
kuda run --target=native adapter/kuda/native/meridiancheck -- dist/airship --jitter dist/jitter
kuda run adapter/kuda/native/replay -- --trace dist/jitter dist/motion
kuda run --target=native adapter/kuda/native/meridiancheck -- dist/motion --motion
```

The first and last frames use the same camera. The first shows the
original mesh and the last is halfway through a fade. The checker
compares all 102 GPU counts with the Kuda projection, checks the
33 expected fade steps, and measures the image difference on each
half of the Bayer pattern after edge filtering.

## Run on a Windows GPU from WSL

Use an x86-64 WSL installation with Windows executable interoperability,
the Linux build tools above, Zig 0.15.2 and a Windows Vulkan driver.
The Kuda runner stays in WSL. It uses Zig to build the same C binding
as a Windows executable, linking against `/mnt/c/Windows/System32/vulkan-1.dll`.
The Windows driver renders the frames. The runner prints the adapter and
driver it used. This path needs no Windows Vulkan SDK.

Use `--windows` if WSL selects Mesa Dozen and stalls while closing the
Vulkan device. Dozen translates Vulkan to Direct3D 12 on the same GPU.
For a CPU check, select [Lavapipe](#vulkan) in Linux.

If WSL reports a socket timeout before the player starts, Kuda retries
the launch up to twice. A live retry starts with fresh pipes and the
original inputs. Kuda discards any frames the producer wrote before the
connection failed. Once Vulkan starts, an error stops the replay.

```sh
kuda run adapter/kuda/native/replay -- --windows solstice dist/windows
kuda run adapter/kuda/native/replay -- --trace dist/windows dist/linux
kuda run adapter/kuda/native/compare -- dist/windows dist/linux
```

Use `--windows=0` or `--windows=1` to select a physical device by its
zero-based index in Windows Vulkan enumeration order. An unavailable
index fails the run. With two adapters, replay the exact same recording
on the second one.

```sh
kuda run adapter/kuda/native/replay -- --windows=1 --trace dist/windows dist/second
kuda run adapter/kuda/native/compare -- dist/windows dist/second
```

[Compare](compare/main.kd) requires identical input, command and pipeline
bytes and indirect counts. For feedback graphs it also checks every
feedback record and all five words of each indirect draw. It compares
both RGBA readbacks against the
same tolerances as WebGPU. Alpha must match exactly. Mean absolute RGB
error must be at most 0.25 on the 0–255 scale and at most 0.1% of RGB
channels may differ by more than 8.

## Record once and replay

```sh
kuda run adapter/kuda/native/replay -- --trace dist/dial dist/rerender
```

This path reads only `frames.bin`, `pipelines.bin` and `inputs.bin`.
It needs neither the original project nor the producer executable. The
[validator](validate/) checks the frame checksums, pass sequence, bindings,
handles, resource usage and sizes before the driver opens. The [Kuda runner](replay/)
extracts WGSL from the actual commands, uses Naga to compile each artifact
and checks the resulting SPIR-V for Vulkan 1.1. The [Vulkan binding](vulkan/player.c)
replays the commands and reads back the first and last RGBA8 frames and
indirect instance counts. Kuda writes the PNGs.

Use trusted projects and captures. Validation checks the command format.
It cannot bound the work a shader performs or predict GPU-written counts.
This offscreen player waits for each submission to finish. It has no
window or presentation loop.

| File | Contents |
|---|---|
| `inputs.bin` | One 12-byte input per frame |
| `frames.bin` | Consecutive KGPU v2 frames including the WGSL, each sized by the header at byte 8 |
| `pipelines.bin` | One 96-byte row per descriptor ID with stage flags, vertex stride, color format, target and binding counts, depth flags and compute entry name |
| `N.wgsl`, `N.spv` | Submitted shader and translated module for artifact N |
| `first.rgba`, `last.rgba` | Raw RGBA8 bytes in top-to-bottom order |
| `indirect.bin` | One little-endian `u32` instance count per indirect draw, in frame and draw order |
| `feedback.bin` | For feedback graphs, one 64-byte GPU reply per frame |
| `arguments.bin` | For feedback graphs, five little-endian `u32` words per indirect draw. Plain draws end in a zero word |
| `timestamps.bin` | With timing enabled, raw KTS1 queue metadata, query status and frame and pass ticks |
| `timing.bin` | When timing succeeds, one little-endian `u64` frame span in nanoseconds per input, including the cold frame |

The native profile supports one resource epoch, one bind group per
pipeline, up to 16 bindings per group and one compute kernel per
descriptor. It accepts opaque triangle lists without a vertex buffer,
with a single `vec4` instance row or with 32-byte mesh vertices containing
position, normal and UV. For instanced meshes, bit 2 of the flags at
byte offset 4 adds a second vertex stream. The first stream keeps its
32-byte mesh stride. Slot 1 supplies a 16-byte `vec4` at location 3 per
instance. Direct and indirect indexed draws support 16-bit and 32-bit
indices. Static index data and CPU-supplied indexed
draw arguments must lie within the last contiguous upload to each buffer.

Render into the surface or up to four `rgba16float` attachments.
Buffer-to-texture copies support `rgba8unorm`, `rgba8unorm-srgb`,
`rgba16float` and `rgba32float`. A `depth32float` attachment
can be the sole output or accompany color. Pipeline byte offset 28
contains a little-endian `u32` with bit 0 for a less-than depth test and
bit 1 for depth writes. Supported values are 0, 1 and 3. Use 3 for a
shadow pass, store the depth image, then sample it in a later pass.
Compute bindings accept stored `depth32float` views with sampled usage.
Use a texel load without a sampler.

Set `SELENA` to select an existing compiler. Otherwise the runner builds
the compiler from the checkout. Set `KUDA`, `KUDA_CC` and `CC` to select
Kuda, its native backend and the Vulkan binding's C compiler.

## Vulkan and Metal fixture readback

The two probes render into a 64 × 64 image without a window and check
every pixel on the CPU. Both consume the native Kuda examples' frame data.

After [building the integrated compiler](../../../docs/kuda.md#build-the-compiler),
put it on your PATH from the Selena repository root.

```sh
export PATH="$PWD/bin:$PATH"
```

The KudaScript runner uses `KUDA` if set, then `bin/kuda` if present, then
`kuda` on your PATH. Run the checks from the repository root.

## Measure frame encoding

```sh
kuda run adapter/kuda/native/check.kd -- bench
```

The [benchmark](bench.kd) calls the same Kuda `Frame` function as the
Scene3D demo. Each run skips the initial upload and measures four complete
animation cycles of 72 frames. It alternates which mode runs first and
reports the median of five runs. Each warm frame must produce 1,424 bytes
in Full mode, 416 bytes in Sparse mode, 688 bytes for a camera change or
528 bytes for a tint change. The last two modes retain every pose.

Timing covers KSCN generation, validation and KGPU encoding on the CPU.
It excludes compilation and GPU work. The benchmark needs no graphics
drivers. Set `KUDA_CC` to select the native compiler.

## Vulkan

```sh
kuda run adapter/kuda/native/check.kd -- vulkan
```

Append `pulse`, `scene` or `cull` to run just one. The runner needs a little-endian
host, a C11 compiler, GCC for Kuda's native backend, Vulkan headers and
loader, `naga` and `spirv-val`. Set `CC` and `KUDA_CC` to select
the compilers. The device must support Vulkan 1.1, an RGBA8 color target
and a queue with graphics and compute support. To select Mesa's software
driver on Linux, set `VK_ICD_FILENAMES` to the installed Lavapipe ICD
manifest, for example `/usr/share/vulkan/icd.d/lvp_icd.json`.

The runner compiles the examples to native executables. Kuda reads the
compiler's JSON plans, checks the binding layouts and extracts the WGSL.
Naga translates the shaders to SPIR-V and `spirv-val` checks the binaries.

## Metal

On an Apple Silicon Mac with the same Kuda compiler and Apple's
command-line development tools, run the following from the repository
root. Both native runners build the Kuda compiler package in a private
directory. The Metal test compiles Meridian’s fleet kernel and links the
Solstice and Meridian render pipelines, including the two vertex streams
for the hull and shadow passes. It renders the [studio material](../../../examples/kuda/studio.sel)
twice to check that the enamel changes color and the inlay stays fixed.

```sh
kuda run adapter/kuda/native/check.kd -- metal
```

To build the inputs on Linux, use a new output directory. This creates
fourteen Metal shaders, seven frame captures and the Objective-C test program.

```sh
kuda run adapter/kuda/native/check.kd -- metal-prepare "$TMPDIR/metal-probe"
```

Copy that directory to the Mac and run these commands inside it.

```sh
xcrun clang -fobjc-arc -Wall -Wextra -Werror -framework Foundation -framework Metal metal.m -o probe
./probe
```

The test compiles Selena's Metal source on the device at runtime. It
uses Metal's shared storage mode and passes the Elio kernel's array
length at compute buffer index 1.

## What the tests check

**Pulse** consumes the Kuda application's packed uniforms and three
commands. Two compute dispatches surround one draw. The same 16-byte
buffer holds compute output and the instance attribute. Three frames
must show red, green and blue triangles in that order.

**ScenePaint** replays the 14 KGPU v2 frames that [Kuda writes to
`scene.bin`](scene.kd). Both hosts use the recorded pose uploads, material
bindings and draw ranges. Vulkan also checks the embedded WGSL bytes.

| Frames | Modes | Expected result |
|---|---|---|
| 1–2 | Pair (0, 1) | Two teal triangles share one draw. The right triangle turns orange on the second frame. |
| 3–6 | Grid (66, 67) | Grouping turns 64 draws into two draws of 32 instances. |
| 7–10 | Stacks (68, 69) | Batching turns 64 draws into four draws of 16 instances, one layer across all 16 stacks. |
| 11–14 | One moving (70, 71) | Both modes draw 27, 1 and 36 instances in order. Only the orange triangle changes size. |

For each four-frame comparison, two players advance through the same two
ticks. The hosts compare all 16,384 RGBA bytes at each tick. In the last
comparison, both players start with 1,024 pose bytes. On tick two the
[sparse update](../../../docs/kuda.md#update-only-changed-poses) replaces
16 bytes at offset 432. The hosts check that the retained pose buffer
matches the full upload. The KGPU frame shrinks from 1,424 to 416 bytes.

**Cull** runs two compute kernels followed by an indirect draw. The
[Kuda test](cull.kd) supplies the camera planes, candidate rows and commands
from the same app as the browser. It independently constructs the expected
visible rows and the 64 × 64 image. Both hosts compare all four draw
arguments, every compacted row and every RGBA byte after the draw.

Run just this check on Vulkan with `kuda run adapter/kuda/native/check.kd -- vulkan cull`.
The five frames reuse the GPU argument buffer. A full grid of 1,024
instances is followed by an empty view, a 256-instance grid and two
256-instance scenes with opposite layer orders.

Both hosts handle these three fixtures and their specific buffer layouts.
Use only trusted, locally generated inputs. A passing software driver run
verifies the Vulkan path on that driver. Hardware performance and
presentation to a window need separate tests.
