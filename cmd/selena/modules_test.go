package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"m31labs.dev/selena/materiallib"
)

const cinemaFixture = `material CinemaFX kind post {
    param tint : color = rgb(1.0, 0.9, 0.8)
    surface(post) -> color {
        return mlToneMapAgX(sceneColor(post.uv).rgb * tint)
    }
}
`

const duplicateHelperFixture = `fn mlToneMapAgX(c: vec3) -> vec3 { return c }
material CinemaFX kind post {
    surface(post) -> color {
        return sceneColor(post.uv).rgb
    }
}
`

func writeFixture(t *testing.T, src string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fx.sel")
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestModulesAllSixCommands(t *testing.T) {
	file := writeFixture(t, cinemaFixture)
	dir := t.TempDir()
	cases := [][]string{
		{"emit", "wgsl", file, "-modules", "cinema"},
		{"check", file, "--modules=cinema"},
		{"inspect", file, "-modules", "cinema"},
		{"graph", "-modules", "cinema", "--format", "dot", file},
		{"shaders", "-modules", "cinema", "--out", filepath.Join(dir, "shaders"), file},
		{"compile", "-modules=cinema", "--bundle", filepath.Join(dir, "bundle"), file},
	}
	for _, args := range cases {
		if err := run(args); err != nil {
			t.Errorf("run %v: %v", args, err)
		}
	}
}

func TestModulesAbsentFlagBackwardCompatible(t *testing.T) {
	file := writeFixture(t, cinemaFixture)
	err := run([]string{"check", file})
	if err == nil || !strings.Contains(err.Error(), "mlToneMapAgX") {
		t.Fatalf("without -modules want unresolved mlToneMapAgX error, got %v", err)
	}
	plain := writeFixture(t, strings.Replace(cinemaFixture, "mlToneMapAgX(sceneColor(post.uv).rgb * tint)", "sceneColor(post.uv).rgb * tint", 1))
	if err := run([]string{"check", plain}); err != nil {
		t.Fatalf("plain check without -modules: %v", err)
	}
}

func TestModulesMissingAndUnknown(t *testing.T) {
	file := writeFixture(t, cinemaFixture)
	for _, args := range [][]string{
		{"check", file, "-modules"},
		{"check", file, "-modules="},
		{"check", file, "--modules", ""},
		{"emit", "wgsl", file, "-modules", "bogus"},
		{"graph", "-modules", "bogus", file},
	} {
		err := run(args)
		if err == nil || !strings.Contains(err.Error(), "module") {
			t.Errorf("run %v: want module error, got %v", args, err)
		}
	}
	if err := run([]string{"check", file, "-modules", "bogus"}); err == nil || !strings.Contains(err.Error(), `"bogus"`) || !strings.Contains(err.Error(), "cinema") {
		t.Fatalf("unknown error should name bogus and list choices, got %v", err)
	}
}

func TestModulesDuplicates(t *testing.T) {
	rest, mods, err := takeModules([]string{"-modules", "cinema,cinema", "--modules=cinema", "-modules", "cinema", "file.sel"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(mods, []materiallib.Module{"cinema"}) {
		t.Fatalf("mods = %v, rest = %v", mods, rest)
	}
	if !slices.Equal(rest, []string{"file.sel"}) {
		t.Fatalf("rest = %v", rest)
	}
}

func TestModulesDuplicateUserHelper(t *testing.T) {
	file := writeFixture(t, duplicateHelperFixture)
	err := run([]string{"check", file, "-modules", "cinema"})
	if err == nil || !strings.Contains(err.Error(), "mlToneMapAgX") {
		t.Fatalf("want duplicate helper error naming mlToneMapAgX, got %v", err)
	}
}

func TestModulesFirstInstanceOrdering(t *testing.T) {
	file := writeFixture(t, cinemaFixture)
	for _, args := range [][]string{
		{"emit", "wgsl", "--first-instance-location", "2", "-modules", "cinema", file},
		{"emit", "wgsl", "-modules", "cinema", "--first-instance-location=2", file},
		{"inspect", "--modules=cinema", "--first-instance-location", "2", file},
		{"inspect", "--first-instance-location=2", file, "-modules", "cinema"},
	} {
		if err := run(args); err != nil {
			t.Errorf("run %v: %v", args, err)
		}
	}
	// check/graph reject --first-instance-location but still accept -modules.
	if err := run([]string{"check", file, "-modules", "cinema", "--first-instance-location", "1"}); err == nil {
		t.Fatal("check should reject --first-instance-location")
	}
}
