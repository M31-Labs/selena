// Native Apple Silicon readback probe for the Selena fixtures.
#import <Foundation/Foundation.h>
#import <Metal/Metal.h>
#include <unistd.h>

#define CHECK(x) do { if (!(x)) { fprintf(stderr, "line %d: %s failed\n", __LINE__, #x); exit(1); } } while (0)
#include "cull.h"

static id<MTLDevice> device;
static id<MTLCommandQueue> queue;
static id<MTLTexture> target;
enum { side = 64 };
typedef uint8_t Image[side*side][4];
static const uint8_t tints[][3] = {{16,191,239}, {255,64,16}};

static id<MTLLibrary> library(NSString *file) {
    NSError *error = nil;
    NSString *source = [NSString stringWithContentsOfFile:file encoding:NSUTF8StringEncoding error:&error];
    id<MTLLibrary> lib = source ? [device newLibraryWithSource:source options:nil error:&error] : nil;
    if (!lib) NSLog(@"%@: %@", file, error);
    CHECK(lib);
    return lib;
}

static id<MTLRenderPipelineState> pipeline(NSString *file) {
    id<MTLLibrary> lib = library(file);
    MTLRenderPipelineDescriptor *desc = [MTLRenderPipelineDescriptor new];
    desc.vertexFunction = [lib newFunctionWithName:@"vertexMain"];
    desc.fragmentFunction = [lib newFunctionWithName:@"fragmentMain"];
    desc.colorAttachments[0].pixelFormat = target.pixelFormat;
    MTLVertexDescriptor *vertex = [MTLVertexDescriptor vertexDescriptor];
    vertex.attributes[0].format = MTLVertexFormatFloat4;
    vertex.attributes[0].bufferIndex = 1; // buffer(0) holds the uniform block.
    vertex.layouts[1].stride = 16;
    vertex.layouts[1].stepFunction = MTLVertexStepFunctionPerInstance;
    vertex.layouts[1].stepRate = 1;
    desc.vertexDescriptor = vertex;
    NSError *error = nil;
    id<MTLRenderPipelineState> p = [device newRenderPipelineStateWithDescriptor:desc error:&error];
    if (!p) NSLog(@"%@: %@", file, error);
    CHECK(p);
    return p;
}

static id<MTLRenderCommandEncoder> begin(id<MTLCommandBuffer> cb, id<MTLRenderPipelineState> p,
                                         id<MTLBuffer> instances) {
    MTLRenderPassDescriptor *pass = [MTLRenderPassDescriptor renderPassDescriptor];
    pass.colorAttachments[0].texture = target;
    pass.colorAttachments[0].loadAction = MTLLoadActionClear;
    pass.colorAttachments[0].storeAction = MTLStoreActionStore;
    pass.colorAttachments[0].clearColor = MTLClearColorMake(0,0,0,1);
    id<MTLRenderCommandEncoder> encoder = [cb renderCommandEncoderWithDescriptor:pass];
    [encoder setRenderPipelineState:p];
    [encoder setVertexBuffer:instances offset:0 atIndex:1];
    return encoder;
}

static void uniforms(id<MTLRenderCommandEncoder> enc, id<MTLBuffer> data) {
    [enc setVertexBuffer:data offset:0 atIndex:0];
    [enc setFragmentBuffer:data offset:0 atIndex:0];
}

static void pixelsFrom(id<MTLCommandBuffer> cb, Image pixels) {
    [cb commit];
    [cb waitUntilCompleted];
    if (cb.error) NSLog(@"%@", cb.error);
    CHECK(cb.status == MTLCommandBufferStatusCompleted);
    [target getBytes:pixels bytesPerRow:side*4 fromRegion:MTLRegionMake2D(0,0,side,side) mipmapLevel:0];
}

static void readback(id<MTLCommandBuffer> cb, BOOL scene, int frame) {
    Image pixels;
    pixelsFrom(cb, pixels);
    int covered[2] = {0};
    for (int i = 0; i < side*side; i++) {
        const uint8_t *p = pixels[i];
        CHECK(p[3] == 255);
        if (!(p[0] | p[1] | p[2])) continue;
        int right = i%side >= side/2;
        if (scene) CHECK(!memcmp(p, tints[frame && right], 3));
        else CHECK(p[frame] == 255 && p[(frame+1)%3] == 0 && p[(frame+2)%3] == 0);
        covered[right]++;
    }
    if (scene) {
        printf("ScenePaint %s: %d left, %d right pixels\n", frame ? "teal/orange" : "shared teal", covered[0], covered[1]);
        for (int i = 0; i < 2; i++) CHECK(covered[i] >= 250 && covered[i] <= 280);
    } else {
        int total = covered[0] + covered[1];
        printf("Pulse %c: %d colored pixels\n", "RGB"[frame], total);
        CHECK(total == 2016 || total == 2080);
    }
}

static id<MTLBuffer> buffer(const void *data, NSUInteger size) {
    id<MTLBuffer> b = [device newBufferWithBytes:data length:size options:MTLResourceStorageModeShared];
    CHECK(b);
    return b;
}

// A tint-only write should affect the enamel while leaving the inlay intact.
static void studio(void) {
    id<MTLRenderPipelineState> render = pipeline(@"studio.metal");
    id<MTLBuffer> instances = buffer((float[]){0,0,1,0.5}, 16);
    float block[32] = {[0]=1, [5]=1, [10]=1, [15]=1, [31]=1};
    Image frames[2];
    for (int i = 0; i < 2; ++i) {
        block[28] = i ? 1 : 0.0625f;
        block[29] = i ? 0.25f : 0.75f;
        block[30] = i ? 0.0625f : 0.9375f;
        id<MTLCommandBuffer> cb = [queue commandBuffer];
        id<MTLRenderCommandEncoder> enc = begin(cb, render, instances);
        uniforms(enc, buffer(block, sizeof(block)));
        [enc drawPrimitives:MTLPrimitiveTypeTriangle vertexStart:0 vertexCount:3 instanceCount:1];
        [enc endEncoding];
        pixelsFrom(cb, frames[i]);
    }
    int stable = 0, changed = 0;
    for (int i = 0; i < side*side; ++i) {
        const uint8_t *p = frames[0][i];
        if (!(p[0] | p[1] | p[2])) continue;
        if (memcmp(p, frames[1][i], 3)) ++changed;
        else ++stable;
    }
    CHECK(changed > 800 && stable > 50 && changed + stable >= 2016);
    printf("Guilloche: %d recolored and %d unchanged lit pixels\\n", changed, stable);
}

static void pulse(void) {
    NSData *stream = [NSData dataWithContentsOfFile:@"pulse.bin"];
    CHECK(stream.length >= 172);
    id<MTLBuffer> params = buffer(stream.bytes, 112);
    id<MTLBuffer> instances = buffer((float[]){0,1,0,1}, 16);
    id<MTLRenderPipelineState> render = pipeline(@"pulse.metal");
    id<MTLFunction> advance = [library(@"advance.metal") newFunctionWithName:@"advance"];
    NSError *error = nil;
    id<MTLComputePipelineState> compute = [device newComputePipelineStateWithFunction:advance error:&error];
    if (!compute) NSLog(@"%@", error);
    CHECK(compute);
    const uint32_t length = 1;
    for (int frame = 0; frame < 3; frame++) {
        id<MTLCommandBuffer> cb = [queue commandBuffer];
        for (int i = 0; i < 3; i++) {
            const uint32_t *c = (const uint32_t *)stream.bytes + 28 + i*5;
            CHECK(c[0] == (i == 1 ? 2u : 1u) && c[1] == 0);
            if (c[0] == 1) {
                CHECK(c[2] == 1 && c[3] == 1 && c[4] == 1);
                id<MTLComputeCommandEncoder> enc = [cb computeCommandEncoder];
                [enc setComputePipelineState:compute];
                [enc setBuffer:instances offset:0 atIndex:0];
                [enc setBytes:&length length:sizeof(length) atIndex:1];
                [enc dispatchThreadgroups:MTLSizeMake(c[2],c[3],c[4]) threadsPerThreadgroup:MTLSizeMake(64,1,1)];
                [enc endEncoding];
            } else {
                CHECK(c[2] == 3 && c[3] == 1);
                id<MTLRenderCommandEncoder> enc = begin(cb, render, instances);
                uniforms(enc, params);
                [enc drawPrimitives:MTLPrimitiveTypeTriangle vertexStart:0 vertexCount:c[2] instanceCount:c[3]];
                [enc endEncoding];
            }
        }
        readback(cb, NO, frame);
    }
}

// Every cell has a colored center and a black corner. Check the tint of
// every covered pixel, then compare the full RGBA images at the same tick.
static unsigned checkGrid(const Image pixels, uint32_t motionTick) {
    unsigned covered = 0;
    for (int y = 0; y < side; y++) {
        for (int x = 0; x < side; x++) {
            const uint8_t *p = pixels[y*side+x];
            CHECK(p[3] == 255);
            if (!(p[0] | p[1] | p[2])) {
                CHECK(x%8 != 4 || y%8 != 4);
                continue;
            }
            CHECK(x%8 != 0 || y%8 != 0);
            int orange = motionTick ? (y/8)*8+x/8 == 27 : (x/8)%2;
            CHECK(!memcmp(p, tints[orange], 3));
            covered++;
        }
    }
    if (motionTick) {
        // Triangle 27 expands past this pixel between ticks one and two.
        const uint8_t *edge = pixels[29*side+28];
        if (motionTick == 1) CHECK(!(edge[0] | edge[1] | edge[2]));
        else CHECK(!memcmp(edge, tints[1], 3));
    }
    return covered;
}

static unsigned checkStacks(const Image pixels, const float *poses, BOOL regrouped) {
    // Sample the four visible layers along the third triangle's center
    // line. Sorting globally by tint turns its teal sample at x+8 orange.
    const int dx[] = {3,5,8,10};
    for (int cell = 0; cell < 16; cell++) {
        int third = regrouped ? 32+cell : 4*cell+2;
        float y = (1.0f-poses[4*third+1])*32.0f;
        CHECK(y >= 0 && y < side && (int)y/16 == cell/4);
        int row = (int)y*side + (cell%4)*16;
        for (int layer = 0; layer < 4; layer++) {
            CHECK(!memcmp(pixels[row+dx[layer]], tints[layer%2], 3));
        }
    }
    unsigned covered = 0;
    for (int i = 0; i < side*side; i++) {
        const uint8_t *p = pixels[i];
        CHECK(p[3] == 255);
        if (!(p[0] | p[1] | p[2])) continue;
        CHECK(!memcmp(p, tints[0], 3) || !memcmp(p, tints[1], 3));
        covered++;
    }
    return covered;
}

// Each player retains its own KGPU buffers and bindings across ticks.
enum { pairPlayer, orderedPlayer, groupedPlayer, stackPlayer, layeredPlayer, fullPlayer, sparsePlayer, playerCount };
typedef struct {
    uint32_t player, tick, draws, instancesPerDraw, uploads;
} SceneFrame;

static void scenePaint(void) {
    const SceneFrame frames[] = {
        {pairPlayer,    1,  1,  2, 1}, {pairPlayer,    2,  2,  1, 1},
        {orderedPlayer, 1, 64,  1, 2}, {groupedPlayer, 1,  2, 32, 2},
        {orderedPlayer, 2, 64,  1, 0}, {groupedPlayer, 2,  2, 32, 0},
        {stackPlayer,   1, 64,  1, 2}, {layeredPlayer, 1,  4, 16, 2},
        {stackPlayer,   2, 64,  1, 0}, {layeredPlayer, 2,  4, 16, 0},
        {fullPlayer,    1,  3,  0, 2}, {sparsePlayer,  1,  3,  0, 2},
        {fullPlayer,    2,  3,  0, 0}, {sparsePlayer,  2,  3,  0, 0},
    };
    const uint32_t motionCounts[] = {27,1,36};
    NSData *stream = [NSData dataWithContentsOfFile:@"scene.bin"];
    id<MTLRenderPipelineState> render = pipeline(@"scene.metal");
    id<MTLBuffer> material[playerCount][2] = {{nil}};
    id<MTLBuffer> poses[playerCount] = {nil};
    uint32_t bindings[playerCount][2] = {{0}};
    Image ordered, grouped;
    NSUInteger offset = 0;
    for (size_t i = 0; i < sizeof(frames)/sizeof(frames[0]); i++) {
        SceneFrame f = frames[i];
        BOOL motion = f.player == fullPlayer || f.player == sparsePlayer;
        BOOL partial = f.player == sparsePlayer && f.tick == 2;
        const uint32_t poseBytes = f.player == pairPlayer ? 32 : 1024;
        CHECK(stream.length-offset >= 96);
        const uint8_t *bytes = (const uint8_t *)stream.bytes + offset;
        const uint32_t *h = (const uint32_t *)bytes;
        CHECK(h[0] == 0x5550474b && h[1] == 0x600002 && h[4] == f.tick && h[5] == 0);
        CHECK(h[2] <= stream.length-offset && h[8] == 96 && h[10] >= 96 && h[10] <= h[2] && h[9] <= h[10]-96);
        uint32_t end = h[8] + h[9], draws = 0, binds = 0, uploads = 0, created = 0;
        uint32_t firstInstance = 0, vertexBytes = 0;
        id<MTLCommandBuffer> cb = [queue commandBuffer];
        id<MTLRenderCommandEncoder> enc = nil;
        for (uint32_t at = h[8]; at < end;) {
            CHECK(end-at >= 8);
            const uint32_t *c = (const uint32_t *)(bytes+at);
            CHECK(c[1] >= 8 && c[1] % 8 == 0 && c[1] <= end-at);
            switch (c[0]) {
            case 0x10: // Buffer
                CHECK(c[1] == 24);
                if (c[2] == 0x10003) {
                    CHECK(!poses[f.player] && c[3] == poseBytes && c[4] == 40);
                    poses[f.player] = [device newBufferWithLength:c[3] options:MTLResourceStorageModeShared];
                    CHECK(poses[f.player]);
                }
                break;
            case 0x13: { // BindGroup with one uniform buffer
                CHECK(c[1] == 32 && c[2] >= 0x10044 && c[2] <= 0x10045);
                CHECK(c[3] == 0x10002 && c[4] == 0 && c[5] == 1);
                CHECK(c[6] >= h[10] && c[6] <= h[2]-24 && c[6] % 4 == 0);
                const uint32_t *entry = (const uint32_t *)(bytes+c[6]);
                CHECK(entry[0] == 0 && entry[1] == 1 && entry[2] >= 0x10004 && entry[2] <= 0x10005);
                CHECK(entry[3] == 0 && entry[4] == 128);
                uint32_t slot = c[2]-0x10044;
                CHECK(!bindings[f.player][slot]);
                bindings[f.player][slot] = entry[2];
                created++;
                break;
            }
            case 0x30: // WriteBuffer
                CHECK(c[1] == 24 && c[4] >= h[10] && c[4] <= h[2] && c[5] <= h[2]-c[4]);
                if (c[2] == 0x10003) {
                    CHECK(poses[f.player] && !vertexBytes && c[3] == (partial ? 432u : 0u));
                    CHECK(c[5] == (partial ? 16u : poseBytes));
                    memcpy((uint8_t *)poses[f.player].contents + c[3], bytes+c[4], c[5]);
                    vertexBytes = c[5];
                } else {
                    CHECK(c[2] >= 0x10004 && c[2] <= 0x10005 && c[3] == 0 && c[5] == 128);
                    uint32_t slot = c[2]-0x10004;
                    CHECK(!material[f.player][slot]);
                    material[f.player][slot] = buffer(bytes+c[4], c[5]);
                    uploads++;
                }
                break;
            case 0x20: // BeginRenderPass
                CHECK(vertexBytes && !enc);
                enc = begin(cb, render, poses[f.player]);
                break;
            case 0x23: // SetVertexBuffer
                CHECK(enc && c[1] == 24 && c[2] == 0 && c[3] == 0x10003 && c[4] == 0 && c[5] == poseBytes);
                break;
            case 0x22: { // SetBindGroup
                CHECK(enc && binds == draws && c[1] == 24 && c[2] == 0 && c[3] == 0x10044 + draws%2);
                uint32_t handle = bindings[f.player][c[3]-0x10044];
                CHECK(handle && material[f.player][handle-0x10004]);
                uniforms(enc, material[f.player][handle-0x10004]);
                binds++;
                break;
            }
            case 0x24: // Draw
                CHECK(enc && binds == draws+1 && draws < f.draws && c[1] == 24);
                CHECK(c[2] == 3 && c[3] == (motion ? motionCounts[draws] : f.instancesPerDraw));
                CHECK(c[4] == 0 && c[5] == firstInstance);
                [enc drawPrimitives:MTLPrimitiveTypeTriangle vertexStart:c[4] vertexCount:c[2]
                      instanceCount:c[3] baseInstance:c[5]];
                firstInstance += c[3];
                draws++;
                break;
            case 0x25: // EndPass
                CHECK(enc);
                [enc endEncoding];
                enc = nil;
                break;
            case 0x11: case 0x12: case 0x18:
            case 0x21: case 0x28: // Fixed resources, layout and submission.
                break;
            default: CHECK(0);
            }
            at += c[1];
        }
        CHECK(!enc && draws == f.draws && binds == draws && uploads == f.uploads && created == uploads);
        CHECK(firstInstance*16 == poseBytes);
        if (f.player == pairPlayer) {
            readback(cb, YES, (int)f.tick-1);
        } else {
            BOOL stacks = f.player == stackPlayer || f.player == layeredPlayer;
            BOOL compare = f.player == groupedPlayer || f.player == layeredPlayer || f.player == sparsePlayer;
            uint8_t (*pixels)[4] = compare ? grouped : ordered;
            pixelsFrom(cb, pixels);
            unsigned covered = stacks ? checkStacks(pixels, poses[f.player].contents, compare)
                                      : checkGrid(pixels, motion ? f.tick : 0);
            // The previous comparison image stays available until the
            // next reference readback, so a frozen animation fails here.
            if (!compare && f.tick == 2) CHECK(memcmp(ordered, grouped, sizeof(ordered)));
            if (compare) CHECK(!memcmp(ordered, grouped, sizeof(ordered)));
            if (f.player == sparsePlayer) CHECK(!memcmp(poses[fullPlayer].contents, poses[sparsePlayer].contents, poseBytes));
            printf("ScenePaint mode %u tick %u: %u draws, %u bytes, %u vertex bytes, %u uniform uploads, %s, %u colored pixels%s\n",
                   (motion ? 70u : stacks ? 68u : 66u) + compare, f.tick, draws, h[2], vertexBytes, uploads,
                   stacks ? "16 stacks" : "64 cells", covered, compare ? ", identical RGBA" : "");
        }
        offset += h[2];
    }
    CHECK(offset == stream.length);
}

static void culling(void) {
    id<MTLLibrary> lib = library(@"compact.metal");
    id<MTLComputePipelineState> kernels[2];
    NSArray *names = @[@"classify", @"scatter"];
    for (int i = 0; i < 2; ++i) {
        NSError *error = nil;
        kernels[i] = [device newComputePipelineStateWithFunction:[lib newFunctionWithName:names[i]] error:&error];
        if (!kernels[i]) NSLog(@"%@", error);
        CHECK(kernels[i]);
    }
    id<MTLRenderPipelineState> render = pipeline(@"cull.metal");
    CullFrame f;
    id<MTLBuffer> rows = [device newBufferWithLength:sizeof(f.rows) options:MTLResourceStorageModeShared];
    id<MTLBuffer> args = [device newBufferWithLength:argumentBytes options:MTLResourceStorageModeShared];
    CHECK(rows && args);
    const uint32_t count = 1024;
    for (int frame = 0; frame < cullFrames; ++frame) {
        loadCull(&f, frame);
        id<MTLBuffer> input = buffer(f.candidates, sizeof(f.candidates));
        id<MTLCommandBuffer> cb = [queue commandBuffer];
        // Separate encoders let Metal track dependencies on ranks, rows
        // and the indirect record without a CPU wait between kernels.
        for (int i = 0; i < 2; ++i) {
            const uint32_t *cmd = f.commands[i];
            id<MTLComputeCommandEncoder> enc = [cb computeCommandEncoder];
            [enc setComputePipelineState:kernels[cmd[1]]];
            [enc setBytes:f.planes length:sizeof(f.planes) atIndex:0];
            [enc setBuffer:input offset:0 atIndex:1];
            [enc setBuffer:rows offset:0 atIndex:2];
            [enc setBuffer:args offset:0 atIndex:3];
            [enc setBytes:&count length:sizeof(count) atIndex:4];
            [enc setBytes:&count length:sizeof(count) atIndex:5];
            [enc dispatchThreadgroups:MTLSizeMake(cmd[2],cmd[3],cmd[4]) threadsPerThreadgroup:MTLSizeMake(64,1,1)];
            [enc endEncoding];
        }
        id<MTLRenderCommandEncoder> enc = begin(cb, render, rows);
        uniforms(enc, buffer(f.uniforms, sizeof(f.uniforms)));
        [enc drawPrimitives:MTLPrimitiveTypeTriangle indirectBuffer:args indirectBufferOffset:f.commands[2][2]];
        [enc endEncoding];
        Image pixels;
        pixelsFrom(cb, pixels);
        verifyCull(&f, frame, args.contents, rows.contents, pixels);
    }
}

// Link Solstice and Meridian against the same mesh and attachment
// formats as the stream. The KGPU readback tests run on Vulkan and WebGPU.
static void checkPipeline(NSString *file, MTLPixelFormat color, NSUInteger streams) {
    id<MTLLibrary> lib = library(file);
    MTLRenderPipelineDescriptor *desc = [MTLRenderPipelineDescriptor new];
    desc.vertexFunction = [lib newFunctionWithName:@"vertexMain"];
    desc.fragmentFunction = [lib newFunctionWithName:@"fragmentMain"];
    CHECK(desc.vertexFunction && desc.fragmentFunction);
    if (streams) desc.depthAttachmentPixelFormat = MTLPixelFormatDepth32Float;
    desc.colorAttachments[0].pixelFormat = color;
    MTLVertexDescriptor *mesh = [MTLVertexDescriptor vertexDescriptor];
    mesh.layouts[1].stride = 32; // Vertex buffer 0 holds the camera uniforms.
    for (NSUInteger i = 0; i < 3; ++i) {
        mesh.attributes[i].format = i == 2 ? MTLVertexFormatFloat2 : MTLVertexFormatFloat3;
        mesh.attributes[i].offset = 12 * i;
        mesh.attributes[i].bufferIndex = 1;
    }
    if (streams == 2) {
        mesh.layouts[2].stride = 16;
        mesh.layouts[2].stepFunction = MTLVertexStepFunctionPerInstance;
        mesh.layouts[2].stepRate = 1;
        mesh.attributes[3].format = MTLVertexFormatFloat4;
        mesh.attributes[3].bufferIndex = 2;
    }
    if (streams) desc.vertexDescriptor = mesh;
    NSError *err = nil;
    id<MTLRenderPipelineState> pipeline = [device newRenderPipelineStateWithDescriptor:desc error:&err];
    if (!pipeline) NSLog(@"%@: %@", file, err);
    CHECK(pipeline);
}

int main(int argc, char **argv) {
    CHECK(argc == 1 || (argc == 2 && chdir(argv[1]) == 0));
    @autoreleasepool {
        device = MTLCreateSystemDefaultDevice();
        CHECK(device && device.hasUnifiedMemory);
        printf("Metal device: %s\n", device.name.UTF8String);
        queue = [device newCommandQueue];
        MTLTextureDescriptor *desc = [MTLTextureDescriptor texture2DDescriptorWithPixelFormat:MTLPixelFormatRGBA8Unorm
            width:side height:side mipmapped:NO];
        desc.storageMode = MTLStorageModeShared;
        desc.usage = MTLTextureUsageRenderTarget;
        target = [device newTextureWithDescriptor:desc];
        CHECK(target && queue);
        checkPipeline(@"shadow.metal", MTLPixelFormatInvalid, 1);
        checkPipeline(@"observatory.metal", MTLPixelFormatRGBA8Unorm, 1);
        id<MTLFunction> classify = [library(@"fleet.metal") newFunctionWithName:@"classify"];
        CHECK(classify);
        id<MTLComputePipelineState> fleet = [device newComputePipelineStateWithFunction:classify error:NULL];
        CHECK(fleet && fleet.maxTotalThreadsPerThreadgroup >= 64);
        checkPipeline(@"casters.metal", MTLPixelFormatInvalid, 2);
        checkPipeline(@"hull.metal", MTLPixelFormatRGBA16Float, 2);
        checkPipeline(@"sky.metal", MTLPixelFormatRGBA16Float, 0);
        checkPipeline(@"environment.metal", MTLPixelFormatRGBA16Float, 0);
        checkPipeline(@"resolve.metal", MTLPixelFormatRGBA8Unorm, 0);
        puts("Solstice and Meridian depth, camera, HDR environment, sky and FXAA pipelines linked");
        studio();
        pulse();
        scenePaint();
        culling();
    }
    return 0;
}
