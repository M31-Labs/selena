package selena

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestPostTextureBindings(t *testing.T) {
	for _, uniforms := range []bool{false, true} {
		t.Run(fmt.Sprintf("uniforms=%t", uniforms), func(t *testing.T) {
			params, scale := "", "1.0"
			if uniforms {
				params, scale = "param intensity : float = 0.5", "intensity"
			}
			src := `material Compose kind post {
    param glow : texture2d format rgba16float
    param mask : texture2d
    ` + params + `
    surface(post) -> color {
        let hdr = sceneColor(post.uv)
        let bloom = sample(glow, post.uv)
        let weight = sample(mask, post.uv).r * ` + scale + `
        return vec4f(hdr.rgb + bloom.rgb * weight, hdr.a)
    }
}`
			res, err := Compile([]byte(src), CompileOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if len(res.Layout.Textures) != 2 {
				t.Fatalf("textures = %+v, want glow and mask", res.Layout.Textures)
			}
			for i, tex := range res.Layout.Textures {
				if tex.Name != []string{"glow", "mask"}[i] || tex.Dimension != "2d" ||
					tex.WGSL.Group != 0 || tex.WGSL.TextureBinding != 5+2*i || tex.WGSL.SamplerBinding != 6+2*i ||
					tex.GL.Uniform != tex.Name || tex.GL.Unit != 2+i ||
					tex.Metal.Texture != 3+i || tex.Metal.Sampler != 3+i {
					t.Errorf("texture %d has wrong binding: %+v", i, tex)
				}
			}
			if res.Layout.Textures[0].Format != "rgba16float" {
				t.Errorf("glow format = %q", res.Layout.Textures[0].Format)
			}
			if res.Layout.WGSL.Group != 0 || res.Layout.WGSL.Binding != 4 || res.Layout.Metal.Buffer != 1 {
				t.Errorf("post uniform slots changed: %+v / %+v", res.Layout.WGSL, res.Layout.Metal)
			}
			for _, a := range res.Artifacts {
				var want []string
				switch a.Target {
				case TargetWGSL:
					want = []string{"@group(0) @binding(5) var glow : texture_2d<f32>", "@group(0) @binding(6) var glowSampler : sampler", "@group(0) @binding(7) var mask : texture_2d<f32>", "@group(0) @binding(8) var maskSampler : sampler", "textureSample(glow, glowSampler, in.v_uv)", "textureSample(_sceneColorTex, _sceneColorSamp, in.v_uv)"}
				case TargetGLSL:
					want = []string{"uniform sampler2D glow;", "uniform sampler2D mask;", "texture2D(glow, v_uv)", "texture2D(_sceneColor, v_uv)"}
				case TargetGLES:
					want = []string{"uniform sampler2D glow;", "uniform sampler2D mask;", "texture(glow, v_uv)", "texture(_sceneColor, v_uv)"}
				case TargetMetal:
					want = []string{"texture2d<float> glow [[texture(3)]], sampler glowSampler [[sampler(3)]]", "texture2d<float> mask [[texture(4)]], sampler maskSampler [[sampler(4)]]", "glow.sample(glowSampler, in.v_uv)", "_sceneColorTex.sample(_sceneColorSamp, in.v_uv)"}
				}
				for _, fragment := range want {
					if !strings.Contains(a.Source+a.Fragment, fragment) {
						t.Errorf("%s missing %q", a.Target, fragment)
					}
				}
			}
		})
	}
}

func TestPostTextureDataAccess(t *testing.T) {
	src, err := os.ReadFile("testdata/conformance/post-textures.sel")
	if err != nil {
		t.Fatal(err)
	}
	res, err := Compile(src, CompileOptions{})
	if err != nil {
		t.Fatal(err)
	}
	tex := res.Layout.Textures[2]
	if tex.Name != "gains" || tex.Format != "r32float" || tex.SampleMode != "load" {
		t.Errorf("gains descriptor = %+v", tex)
	}
	if got := res.Layout.Requires.GLTexSizeUniforms; len(got) != 1 || got[0] != "_texSize_gains" {
		t.Errorf("GL texture size uniforms = %v", got)
	}
	for _, a := range res.Artifacts {
		var want string
		switch a.Target {
		case TargetWGSL:
			want = "textureLoad(gains, vec2<i32>(ix, 0i), 0).r"
		case TargetGLSL:
			want = "uniform highp vec2 _texSize_gains;"
		case TargetGLES:
			want = "texelFetch(gains, ivec2(ix, 0), 0).r"
		case TargetMetal:
			want = "gains.read(uint2(ix, 0), 0).r"
		}
		if !strings.Contains(a.Source+a.Fragment, want) {
			t.Errorf("%s missing %q", a.Target, want)
		}
	}
}

func TestPostTextureDiagnostics(t *testing.T) {
	for _, tc := range []struct{ params, want string }{
		{"param tex : texture2d = 1.0", "defaults for texture2d are not supported"},
		{"param tex : texture2d\nparam tex : float", "duplicate param"},
		{"param tex : texture2d\nparam texSampler : float", "conflicts with"},
		{"param tex : textureCube", "textureCube params are not supported in post"},
		{"param tex : texture2d format r32float", "WebGPU cannot filter"},
	} {
		t.Run(tc.params, func(t *testing.T) {
			body := "return sceneColor(post.uv)"
			if strings.Contains(tc.params, "format r32float") {
				body = "return sample(tex, post.uv)"
			}
			_, err := Compile([]byte("material Bad kind post {\n"+tc.params+"\nsurface(post) -> color { "+body+" }\n}"), CompileOptions{})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
		})
	}
	for _, name := range []string{"_sceneColorTex", "_sceneColorSamp", "_sceneDepthTex", "_sceneDepthSamp", "_sceneColor", "_sceneDepth", "_sceneSize", "_postPositions", "_postUVs", "PostInput", "PostOutput", "PostOut", "UserUniforms", "v_uv"} {
		t.Run(name, func(t *testing.T) {
			_, err := Compile([]byte("material Bad kind post {\nparam "+name+" : texture2d\nsurface(post) -> color { return sceneColor(post.uv) }\n}"), CompileOptions{})
			if err == nil || !strings.Contains(err.Error(), "reserved") {
				t.Fatalf("error = %v, want a reserved-name diagnostic", err)
			}
		})
	}
}
