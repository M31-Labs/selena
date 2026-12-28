// Shared native bindings for the binary frames emitted by cull.kd.
#include <stdint.h>
#include <stdio.h>
#include <string.h>

enum { cullFrames = 5, argumentBytes = 4176 };
typedef struct {
    uint8_t uniforms[112];
    uint32_t commands[3][5];
    uint32_t argumentSize;
    uint8_t planes[96], candidates[16384];
    uint32_t expected[4];
    uint8_t rows[16384], pixels[16384];
} CullFrame;

static void loadCull(CullFrame *f, int frame) {
    static const char *files[] = {"full.bin", "empty.bin", "half.bin", "orange.bin", "teal.bin"};
    FILE *file = fopen(files[frame], "rb");
    CHECK(file && sizeof(*f) == 49440 && fread(f, sizeof(*f), 1, file) == 1);
    fclose(file);
    const uint32_t commands[][5] = {{1,0,16,1,1}, {1,1,16,1,1}, {5,0,0,0,0}};
    CHECK(!memcmp(f->commands, commands, sizeof(commands)) && f->argumentSize == argumentBytes);
}

static void verifyCull(const CullFrame *f, int frame, const void *args, const void *rows, const void *pixels) {
    CHECK(f->expected[1] <= 1024 && !memcmp(args, f->expected, 16));
    CHECK(!memcmp(rows, f->rows, 16 * f->expected[1]));
    CHECK(!memcmp(pixels, f->pixels, sizeof(f->pixels)));
    printf("Cull frame %d: %u ordered instances, indirect draw, 16384 matching RGBA bytes\n", frame+1, f->expected[1]);
}
