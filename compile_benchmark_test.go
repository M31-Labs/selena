package selena_test

import (
	"os"
	"testing"

	"m31labs.dev/selena"
	"m31labs.dev/selena/materiallib"
)

// BenchmarkCompileWave6 measures compiling example materials with and without
// the lowering/IR optimizer, with the material library linked where needed.
func BenchmarkCompileWave6(b *testing.B) {
	b.Run("SceneLit", func(b *testing.B) {
		src, err := os.ReadFile("examples/scene-lit.sel")
		if err != nil {
			b.Fatalf("read examples/scene-lit.sel: %v", err)
		}
		b.Run("NoOpt", func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := materiallib.Compile(src, selena.CompileOptions{}, materiallib.Lighting); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run("Optimize", func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := materiallib.Compile(src, selena.CompileOptions{Optimize: true}, materiallib.Lighting); err != nil {
					b.Fatal(err)
				}
			}
		})
	})

	b.Run("SculptedRock", func(b *testing.B) {
		src, err := os.ReadFile("examples/material-library/sculpted-rock.sel")
		if err != nil {
			b.Fatalf("read examples/material-library/sculpted-rock.sel: %v", err)
		}
		b.Run("NoOpt", func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := materiallib.Compile(src, selena.CompileOptions{}, materiallib.Surface); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run("Optimize", func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := materiallib.Compile(src, selena.CompileOptions{Optimize: true}, materiallib.Surface); err != nil {
					b.Fatal(err)
				}
			}
		})
	})

	b.Run("SubsurfaceSkin", func(b *testing.B) {
		src, err := os.ReadFile("examples/material-library/skin.sel")
		if err != nil {
			b.Fatalf("read examples/material-library/skin.sel: %v", err)
		}
		b.Run("NoOpt", func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := materiallib.Compile(src, selena.CompileOptions{}, materiallib.Lighting, materiallib.Game); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run("Optimize", func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := materiallib.Compile(src, selena.CompileOptions{Optimize: true}, materiallib.Lighting, materiallib.Game); err != nil {
					b.Fatal(err)
				}
			}
		})
	})
}
