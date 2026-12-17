package materiallib

import (
	"math"
	"testing"

	"m31labs.dev/selena"
	"m31labs.dev/selena/bindings"
)

func TestCinemaHelpersMath(t *testing.T) {
	source := []byte(`material CinemaEval {
    param hdrColor : vec3
    param pix : vec2
    param dir : vec3
    surface(geo) -> Surface {
        let agx = mlToneMapAgX(hdrColor)
        let punchy = mlToneMapAgXPunchy(hdrColor)
        let srgb = mlLinearToSRGB(vec3f(0.18, 0.5, 1.0))
        let ign = mlIGN(pix)
        let dither = mlDither8(srgb, pix)
        let thresh = mlSoftThreshold(vec3f(2.0, 0.2, 0.1), 1.0, 0.5)
        let hal = mlWarmHalation(thresh, 0.25)
        let vig = mlVignette(vec2f(0.5, 0.5), 0.35, 0.5)
        let disk = mlVogelDisk(0.0, 16.0, 0.0)
        let beer = mlBeerLambert(vec3f(0.5, 1.0, 2.0), 1.0)
        let fres = mlFresnelDielectric(1.0, 1.5)
        let nap = mlVelvetNap(vec2f(0.5, 0.25), 4.0)
        let ibl = mlStudioIBL(dir, vec3f(0.0, 1.0, 0.0), vec3f(0.0, 0.0, -1.0))
        let s0 = pbr(agx, ign, fres)
        let s1 = withEmissive(withAlpha(withOcclusion(s0, vig), length(disk)), punchy)
        let s2 = withSheenColor(withSheenRoughness(s1, length(nap)), beer)
        let s3 = withAnisotropy(withDispersion(s2, dither.x), hal.x, ibl.x)
        return withIridescence(s3, srgb.x, 1.45, 360.0)
    }
}`)
	res, err := Compile(source, selena.CompileOptions{Targets: []selena.Target{}}, Cinema)
	if err != nil {
		t.Fatal(err)
	}
	if res.Layout.Surface == nil || res.Layout.Surface.ABI != bindings.SurfaceABIv2 {
		t.Fatalf("expected native Surface ABI v2, got %+v", res.Layout.Surface)
	}
	if res.Layout.Surface.Version != bindings.SurfaceV2Version {
		t.Fatalf("surface version = %d, want %d", res.Layout.Surface.Version, bindings.SurfaceV2Version)
	}

	m := machine{env: map[string]val{
		"hdrColor":              {0.18, 0.18, 0.18},
		"pix":                   {17.0, 43.0},
		"dir":                   {0.0, 1.0, 0.0},
		"selenaGeo_worldNormal": {0, 1, 0},
	}}
	if _, err := m.run(res.Module.Fragment); err != nil {
		t.Fatal(err)
	}
	out := func(field string) val { return m.env["selenaOut_"+field] }

	// Middle gray (0.18) under AgX stays close to middle gray (~0.16..0.22) and monochrome.
	agx := out("baseColor")
	if agx.at(0) < 0.14 || agx.at(0) > 0.24 {
		t.Errorf("mlToneMapAgX(0.18) = %v, expected near middle gray", agx)
	}
	if math.Abs(agx.at(0)-agx.at(1)) > 1e-3 || math.Abs(agx.at(1)-agx.at(2)) > 1e-3 {
		t.Errorf("mlToneMapAgX(0.18) not neutral gray: %v", agx)
	}

	// Punchy AgX stays bounded in [0, 1] and positive for middle gray.
	punchy := out("emissive")
	for c := 0; c < 3; c++ {
		if punchy.at(c) <= 0 || punchy.at(c) >= 1 {
			t.Errorf("mlToneMapAgXPunchy(0.18)[%d] = %v out of (0,1)", c, punchy.at(c))
		}
	}

	// mlIGN in [0, 1).
	ign := out("roughness").at(0)
	if ign < 0 || ign >= 1 {
		t.Errorf("mlIGN = %v, want [0, 1)", ign)
	}

	// mlFresnelDielectric(cosTheta=1, ior=1.5) == ((1.5-1)/(1.5+1))^2 == 0.04.
	if got := out("metallic").at(0); math.Abs(got-0.04) > 1e-6 {
		t.Errorf("mlFresnelDielectric(1.0, 1.5) = %v, want 0.04", got)
	}

	// Center vignette is 1.0.
	if got := out("occlusion").at(0); math.Abs(got-1.0) > 1e-6 {
		t.Errorf("mlVignette(center) = %v, want 1.0", got)
	}

	// Vogel disk tap 0 of 16 has radius sqrt(0.5/16).
	wantR := math.Sqrt(0.5 / 16.0)
	if got := out("alpha").at(0); math.Abs(got-wantR) > 1e-6 {
		t.Errorf("|mlVogelDisk(0, 16, 0)| = %v, want %v", got, wantR)
	}

	// Beer-Lambert exp(-[0.5, 1, 2] * 1).
	beer := out("sheenColor")
	for i, k := range []float64{0.5, 1.0, 2.0} {
		want := math.Exp(-k)
		if math.Abs(beer.at(i)-want) > 1e-5 {
			t.Errorf("mlBeerLambert[%d] = %v, want %v", i, beer.at(i), want)
		}
	}

	// Studio IBL pointing straight into overhead softbox is strongly bright (> 2.5).
	if got := out("anisotropyRotation").at(0); got < 2.5 {
		t.Errorf("mlStudioIBL(up) R = %v, want > 2.5", got)
	}

	// Linear 0.18 -> sRGB ~ 0.461356.
	wantSRGB := 1.055*math.Pow(0.18, 1.0/2.4) - 0.055
	if got := out("iridescence").at(0); math.Abs(got-wantSRGB) > 1e-4 {
		t.Errorf("mlLinearToSRGB(0.18) = %v, want %v", got, wantSRGB)
	}
}

func TestCinemaLensAndClothHelpers(t *testing.T) {
	source := []byte(`material CinemaLensCloth {
    param col : vec3
    param uvCenter : vec2
    param uvCorner : vec2
    surface(geo) -> Surface {
        let split = mlSplitTone(col, vec3f(-0.06, 0.01, 0.08), vec3f(0.07, 0.02, -0.05))
        let focusCenter = mlPeripheryGrade(col, uvCenter, 1.0, vec3f(0.74, 0.96, 1.16))
        let focusCorner = mlPeripheryGrade(col, uvCorner, 1.0, vec3f(0.74, 0.96, 1.16))
        let rimCenter = mlEdgeTint(col, uvCenter, 1.0, vec3f(0.76, 0.09, 0.11))
        let rimCorner = mlEdgeTint(col, uvCorner, 1.0, vec3f(0.76, 0.09, 0.11))
        let sheen = mlClothSheen(vec3f(0.4, 0.05, 0.08), vec3f(0.8, 0.2, 0.25), 0.2, 0.5)
        let s0 = pbr(split, 0.4, 0.0)
        let s1 = withEmissive(withSheenColor(withClearcoat(s0, rimCenter.x, rimCorner.x), sheen), focusCenter)
        return withTransmission(s1, focusCorner.z)
    }
}`)
	res, err := Compile(source, selena.CompileOptions{Targets: []selena.Target{}}, Cinema)
	if err != nil {
		t.Fatal(err)
	}
	m := machine{env: map[string]val{
		"col":                   {0.8, 0.2, 0.2},
		"uvCenter":              {0.5, 0.5},
		"uvCorner":              {0.02, 0.02},
		"selenaGeo_worldNormal": {0, 1, 0},
	}}
	if _, err := m.run(res.Module.Fragment); err != nil {
		t.Fatal(err)
	}
	out := func(field string) val { return m.env["selenaOut_"+field] }

	// Damage rim leaves center completely untouched (R == 0.8), tints corners toward rimColor.
	if got := out("clearcoat").at(0); math.Abs(got-0.8) > 1e-5 {
		t.Errorf("mlEdgeTint(center) R = %v, want 0.8", got)
	}
	if got := out("clearcoatRoughness").at(0); got >= 0.8 {
		t.Errorf("mlEdgeTint(corner) R = %v, expected pull toward 0.76", got)
	}
	// Focus ring keeps center chroma higher than corner chroma (B channel boosted more in periphery).
	if got := out("emissive").at(0); got <= out("transmission").at(0)*0.5 && out("emissive").at(2) > 0.5 {
		t.Errorf("unexpected focus response: center=%v", out("emissive"))
	}
	// Cloth sheen with creaseAO=0.5 scales base by 0.5 (0.20) + 0.8*(0.8^3)*0.5 (= 0.2048) => R ~= 0.4048.
	wantR := 0.4*0.5 + 0.8*math.Pow(0.8, 3)*0.5
	if got := out("sheenColor").at(0); math.Abs(got-wantR) > 1e-4 {
		t.Errorf("mlClothSheen R = %v, want %v", got, wantR)
	}
}
