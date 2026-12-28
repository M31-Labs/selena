# Native Vulkan and Metal readback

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
directory. The Metal test also renders the [studio material](../../../examples/kuda/studio.sel)
twice to check that the enamel changes color and the inlay stays fixed.

```sh
kuda run adapter/kuda/native/check.kd -- metal
```

To build the inputs on Linux, use a new output directory. This creates
six Metal shaders, seven frame captures and the Objective-C test program.

```sh
KUDA_CC=gcc kuda run adapter/kuda/native/check.kd -- metal-prepare "$TMPDIR/metal-probe"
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
