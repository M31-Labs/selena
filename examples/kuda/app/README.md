# Pulse in a Kuda application

After [building the integrated Kuda compiler](../../../docs/kuda.md#build-the-compiler),
start the preview from the Selena repository root. It builds the shader
package and Kuda application on first use.

```sh
export PATH="$PWD/bin:$PATH"
kuda run serve.kd -- pulse
```

Open [Pulse](http://127.0.0.1:8000/app/) in a WebGPU browser. Select **Next frame** to cycle the triangle from red to green to blue. Press Ctrl+C in the terminal to stop the server.

The generated package in `../pulse` exports a shader plan, uniform defaults and a frame function. [main.kd](main.kd) calls that function to dispatch a compute kernel and draw one triangle. It appends another dispatch using `std.selena`, so the color advances twice per click. The two dispatches and the draw share a single instance buffer on the GPU.

[app.mjs](app.mjs) loads the application’s `app.wasm` and Kuda's generated `kgpu.mjs`.
[The frame producer](stream.kd) encodes compute, render and compute passes
in one KGPU v2 stream. The page supplies a new canvas view on each click.
The player reuses the GPU buffers and submits all three passes together.
