package materiallib

import (
	"fmt"
	"math"
	"testing"

	"m31labs.dev/selena"
)

// cinemaProbe compiles a `-> color` material whose surface runs body and
// returns the vec3 expression ret, then evaluates it on the CPU over the IR
// every backend emits. env supplies the material params.
func cinemaProbe(t *testing.T, params, body, ret string, env map[string]val) val {
	t.Helper()
	src := fmt.Sprintf("material Probe {\n%s\n    surface(geo) -> color {\n%s\n        return %s\n    }\n}\n", params, body, ret)
	res, err := Compile([]byte(src), selena.CompileOptions{Targets: []selena.Target{}}, Cinema)
	if err != nil {
		t.Fatalf("compile %s: %v", ret, err)
	}
	if env == nil {
		env = map[string]val{}
	}
	for k, v := range env {
		for i := range v {
			env[k][i] = f32(v[i])
		}
	}
	got, err := machine{env: env}.run(res.Module.Fragment)
	if err != nil {
		t.Fatalf("evaluate %s: %v", ret, err)
	}
	return got
}

func closeTo(t *testing.T, name string, got val, want []float64, tol float64) {
	t.Helper()
	for i, w := range want {
		if math.Abs(got.at(i)-w) > tol {
			t.Errorf("%s = %v, want %v (tolerance %g)", name, got[:len(want)], want, tol)
			return
		}
	}
}

func TestCinemaToneMapping(t *testing.T) {
	const params = "    param c : vec3"
	env := func(x float64) map[string]val { return map[string]val{"c": {x, x, x}} }

	// Middle gray (0.18) under AgX stays close to middle gray and neutral.
	agx := cinemaProbe(t, params, "", "mlToneMapAgX(c)", env(0.18))
	if agx[0] < 0.14 || agx[0] > 0.24 {
		t.Errorf("mlToneMapAgX(0.18) = %v, want near 0.18", agx)
	}
	if math.Abs(agx[0]-agx[1]) > 1e-3 || math.Abs(agx[1]-agx[2]) > 1e-3 {
		t.Errorf("mlToneMapAgX(0.18) is not neutral: %v", agx)
	}

	// Both curves stay inside [0, 1], black maps to near black, and a bright
	// input maps to near white.
	for _, fn := range []string{"mlToneMapAgX", "mlToneMapAgXPunchy"} {
		for _, x := range []float64{0, 0.18, 1, 16, 1000} {
			got := cinemaProbe(t, params, "", fn+"(c)", env(x))
			for i := 0; i < 3; i++ {
				if got[i] < 0 || got[i] > 1 {
					t.Errorf("%s(%g)[%d] = %v, outside [0, 1]", fn, x, i, got[i])
				}
			}
		}
		if dark := cinemaProbe(t, params, "", fn+"(c)", env(0)); dark[0] > 0.01 {
			t.Errorf("%s(0) = %v, want near 0", fn, dark)
		}
		if hot := cinemaProbe(t, params, "", fn+"(c)", env(1000)); hot[0] < 0.9 {
			t.Errorf("%s(1000) = %v, want near 1", fn, hot)
		}
	}

	// Both curves are non-decreasing over 32 increasing grey inputs.
	for _, fn := range []string{"mlToneMapAgX", "mlToneMapAgXPunchy"} {
		prev := -1.0
		for i := 0; i < 32; i++ {
			x := 0.001 * math.Pow(1.4, float64(i))
			got := cinemaProbe(t, params, "", fn+"(c)", env(x))
			if got[0] < prev-1e-6 {
				t.Errorf("%s decreases at input %g: %v after %v", fn, x, got[0], prev)
			}
			prev = got[0]
		}
	}

	// The punchy curve has more chroma than the base curve on a saturated input.
	sat := map[string]val{"c": {0.5, 0.1, 0.05}}
	base := cinemaProbe(t, params, "", "mlToneMapAgX(c)", sat)
	punch := cinemaProbe(t, params, "", "mlToneMapAgXPunchy(c)", sat)
	spread := func(v val) float64 {
		return math.Max(v[0], math.Max(v[1], v[2])) - math.Min(v[0], math.Min(v[1], v[2]))
	}
	if spread(punch) <= spread(base) {
		t.Errorf("punchy chroma %v is not above base chroma %v", spread(punch), spread(base))
	}

	// Linear 0.18 -> sRGB 0.461356; 0.001 uses the linear segment; 1 stays 1.
	srgb := cinemaProbe(t, "", "", "mlLinearToSRGB(vec3f(0.18, 0.001, 1.0))", nil)
	closeTo(t, "mlLinearToSRGB", srgb, []float64{1.055*math.Pow(0.18, 1.0/2.4) - 0.055, 0.001 * 12.92, 1}, 1e-4)
}

func TestCinemaDitherAndNoise(t *testing.T) {
	const params = "    param pix : vec2"
	for _, p := range []val{{17, 43}, {0, 0}, {1023, 511}, {300.5, 8.25}} {
		env := map[string]val{"pix": append(val{}, p...)}
		ign := cinemaProbe(t, params, "", "vec3f(mlIGN(pix), 0.0, 0.0)", env)
		if ign[0] < 0 || ign[0] >= 1 {
			t.Errorf("mlIGN(%v) = %v, want [0, 1)", p, ign[0])
		}
		// The dither offset is at most half an 8-bit step in either direction.
		d := cinemaProbe(t, params, "", "mlDither8(vec3f(0.5, 0.5, 0.5), pix)", env)
		for i := 0; i < 3; i++ {
			if math.Abs(d[i]-0.5) > 0.5/255+1e-6 {
				t.Errorf("mlDither8(0.5) at %v = %v, offset above half a step", p, d)
			}
		}
	}
	// Dithering never leaves [0, 1].
	env := map[string]val{"pix": {5, 9}}
	for _, edge := range []string{"0.0", "1.0"} {
		d := cinemaProbe(t, params, "", "mlDither8(vec3f("+edge+", "+edge+", "+edge+"), pix)", env)
		for i := 0; i < 3; i++ {
			if d[i] < 0 || d[i] > 1 {
				t.Errorf("mlDither8(%s) = %v, outside [0, 1]", edge, d)
			}
		}
	}
}

func TestCinemaBloomAndVignette(t *testing.T) {
	// Below the threshold minus the knee nothing passes; far above it the
	// color passes almost unchanged.
	below := cinemaProbe(t, "", "", "mlSoftThreshold(vec3f(0.2, 0.1, 0.05), 1.0, 0.25)", nil)
	closeTo(t, "mlSoftThreshold(below)", below, []float64{0, 0, 0}, 1e-6)
	above := cinemaProbe(t, "", "", "mlSoftThreshold(vec3f(4.0, 2.0, 1.0), 1.0, 0.25)", nil)
	closeTo(t, "mlSoftThreshold(above)", above, []float64{4.0 * 3.0 / 4.0, 2.0 * 3.0 / 4.0, 1.0 * 3.0 / 4.0}, 1e-5)
	// Inside the knee the output is partial.
	knee := cinemaProbe(t, "", "", "mlSoftThreshold(vec3f(1.0, 1.0, 1.0), 1.0, 0.5)", nil)
	if knee[0] <= 0 || knee[0] >= 1 {
		t.Errorf("mlSoftThreshold(at threshold) = %v, want inside (0, 1)", knee)
	}

	// Halation adds the tint scaled by luminance and strength, and strength 0 adds nothing.
	hal := cinemaProbe(t, "", "", "mlWarmHalation(vec3f(1.0, 1.0, 1.0), 0.25)", nil)
	closeTo(t, "mlWarmHalation", hal, []float64{1.25, 1 + 0.25*0.36, 1 + 0.25*0.14}, 1e-5)
	none := cinemaProbe(t, "", "", "mlWarmHalation(vec3f(0.3, 0.2, 0.1), 0.0)", nil)
	closeTo(t, "mlWarmHalation(0)", none, []float64{0.3, 0.2, 0.1}, 1e-6)

	// The vignette is 1 at the centre and 1 - strength far from it.
	v := cinemaProbe(t, "", "", "vec3f(mlVignette(vec2f(0.5, 0.5), 0.35, 0.5), mlVignette(vec2f(0.0, 0.0), 0.35, 0.5), mlVignette(vec2f(0.5, 0.5), 0.0, 0.5))", nil)
	closeTo(t, "mlVignette", v, []float64{1, 0.65, 1}, 1e-5)
}

func TestCinemaOptics(t *testing.T) {
	// Vogel disk tap 0 of 16 has radius sqrt(0.5/16); with count 16 every tap
	// is inside the unit disk and the first tap at angle 0 lies on +X.
	r := cinemaProbe(t, "", "", "vec3f(length(mlVogelDisk(0.0, 16.0, 0.0)), mlVogelDisk(0.0, 16.0, 0.0).x, mlVogelDisk(0.0, 16.0, 0.0).y)", nil)
	closeTo(t, "mlVogelDisk(0)", r, []float64{math.Sqrt(0.5 / 16), math.Sqrt(0.5 / 16), 0}, 1e-6)
	last := cinemaProbe(t, "", "", "vec3f(length(mlVogelDisk(15.0, 16.0, 0.7)), 0.0, 0.0)", nil)
	closeTo(t, "mlVogelDisk(15)", last, []float64{math.Sqrt(15.5 / 16)}, 1e-5)

	// Beer-Lambert exp(-k * d); zero distance transmits everything.
	beer := cinemaProbe(t, "", "", "mlBeerLambert(vec3f(0.5, 1.0, 2.0), 1.0)", nil)
	closeTo(t, "mlBeerLambert", beer, []float64{math.Exp(-0.5), math.Exp(-1), math.Exp(-2)}, 1e-5)
	clear := cinemaProbe(t, "", "", "mlBeerLambert(vec3f(0.5, 1.0, 2.0), 0.0)", nil)
	closeTo(t, "mlBeerLambert(0)", clear, []float64{1, 1, 1}, 1e-6)

	// Fresnel at normal incidence is ((n-1)/(n+1))^2; at grazing it is 1.
	fres := cinemaProbe(t, "", "", "vec3f(mlFresnelDielectric(1.0, 1.5), mlFresnelDielectric(0.0, 1.5), mlFresnelDielectric(1.0, 1.0))", nil)
	closeTo(t, "mlFresnelDielectric", fres, []float64{0.04, 1, 0}, 1e-6)

	// Luminance uses the Rec.709 weights.
	lum := cinemaProbe(t, "", "", "vec3f(mlLuminance(vec3f(1.0, 0.0, 0.0)), mlLuminance(vec3f(0.0, 1.0, 0.0)), mlLuminance(vec3f(0.0, 0.0, 1.0)))", nil)
	closeTo(t, "mlLuminance", lum, []float64{0.2126, 0.7152, 0.0722}, 1e-6)
}

func TestCinemaStudioAndNap(t *testing.T) {
	const params = "    param dir : vec3"
	// Looking straight at the key softbox is bright; looking straight down is dark.
	up := cinemaProbe(t, params, "", "mlStudioIBL(dir, vec3f(0.0, 1.0, 0.0), vec3f(0.0, 0.0, -1.0))", map[string]val{"dir": {0, 1, 0}})
	if up[0] < 2.5 {
		t.Errorf("mlStudioIBL(up) R = %v, want > 2.5", up[0])
	}
	down := cinemaProbe(t, params, "", "mlStudioIBL(dir, vec3f(0.0, 1.0, 0.0), vec3f(0.0, 0.0, -1.0))", map[string]val{"dir": {0, -1, 0}})
	if down[0] > 0.1 {
		t.Errorf("mlStudioIBL(down) R = %v, want < 0.1", down[0])
	}
	// The direction is normalized inside.
	scaled := cinemaProbe(t, params, "", "mlStudioIBL(dir, vec3f(0.0, 1.0, 0.0), vec3f(0.0, 0.0, -1.0))", map[string]val{"dir": {0, 5, 0}})
	closeTo(t, "mlStudioIBL(scaled)", scaled, []float64{up[0], up[1], up[2]}, 1e-4)

	// The nap offset at a fixed point matches the closed form.
	uv, scale := [2]float64{0.5, 0.25}, 4.0
	px, py := uv[0]*scale, uv[1]*scale
	nx := math.Sin(px*2.7+math.Cos(py*2.1))*0.6 + math.Cos(px*5.9-py*4.3)*0.4
	ny := math.Cos(py*2.9+math.Sin(px*2.3))*0.6 + math.Sin(py*5.3+px*4.7)*0.4
	nap := cinemaProbe(t, "", "", "vec3f(mlVelvetNap(vec2f(0.5, 0.25), 4.0), 0.0)", nil)
	closeTo(t, "mlVelvetNap", nap, []float64{nx, ny, 0}, 1e-4)
}

func TestCinemaGrading(t *testing.T) {
	const params = "    param col : vec3\n    param uv : vec2\n    param tint : vec3"
	env := func(uv val) map[string]val {
		return map[string]val{"col": {0.8, 0.2, 0.2}, "uv": uv, "tint": {0.2, 0.4, 0.9}}
	}
	centre, corner := val{0.5, 0.5}, val{0.02, 0.02}
	col := []float64{0.8, 0.2, 0.2}
	dist := func(a val, b []float64) float64 {
		return math.Sqrt((a[0]-b[0])*(a[0]-b[0]) + (a[1]-b[1])*(a[1]-b[1]) + (a[2]-b[2])*(a[2]-b[2]))
	}

	// Split tone: a mid-luminance pixel is unchanged and a dark pixel moves with shadowTint.
	mid := cinemaProbe(t, "", "", "mlSplitTone(vec3f(0.48, 0.48, 0.48), vec3f(-0.10, 0.05, 0.20), vec3f(0.15, -0.05, 0.10))", nil)
	closeTo(t, "mlSplitTone(mid)", mid, []float64{0.48, 0.48, 0.48}, 1e-5)
	dark := cinemaProbe(t, "", "", "mlSplitTone(vec3f(0.01, 0.01, 0.01), vec3f(-0.10, 0.05, 0.20), vec3f(0.15, -0.05, 0.10))", nil)
	closeTo(t, "mlSplitTone(dark)", dark, []float64{0.01 * 0.90, 0.01 * 1.05, 0.01 * 1.20}, 1e-5)
	bright := cinemaProbe(t, "", "", "mlSplitTone(vec3f(1.0, 1.0, 1.0), vec3f(-0.10, 0.05, 0.20), vec3f(0.15, -0.05, 0.10))", nil)
	closeTo(t, "mlSplitTone(bright)", bright, []float64{1.15, 0.95, 1.10}, 1e-5)

	// mlPeripheryGrade: amount 0 is the identity. At amount 1 the centre moves
	// little (at most 0.135 of the way toward luminance * tint) and the corner
	// moves further.
	off := cinemaProbe(t, params, "", "mlPeripheryGrade(col, uv, 0.0, tint)", env(corner))
	closeTo(t, "mlPeripheryGrade(amount 0)", off, col, 1e-6)
	luma := 0.2126*0.8 + 0.7152*0.2 + 0.0722*0.2
	target := []float64{luma * 0.2, luma * 0.4, luma * 0.9}
	atCentre := cinemaProbe(t, params, "", "mlPeripheryGrade(col, uv, 1.0, tint)", env(centre))
	atCorner := cinemaProbe(t, params, "", "mlPeripheryGrade(col, uv, 1.0, tint)", env(corner))
	wantCentre := make([]float64, 3)
	wantCorner := make([]float64, 3)
	for i := range col {
		wantCentre[i] = col[i] + (target[i]-col[i])*0.15*0.90
		wantCorner[i] = col[i] + (target[i]-col[i])*0.71*0.90
	}
	closeTo(t, "mlPeripheryGrade(centre)", atCentre, wantCentre, 1e-4)
	closeTo(t, "mlPeripheryGrade(corner)", atCorner, wantCorner, 1e-4)
	// The response is linear in amount: at 0.5 the weights halve.
	half := func(uv val) val { return cinemaProbe(t, params, "", "mlPeripheryGrade(col, uv, 0.5, tint)", env(uv)) }
	halfCentre := make([]float64, 3)
	halfCorner := make([]float64, 3)
	for i := range col {
		halfCentre[i] = col[i] + (target[i]-col[i])*0.0675
		halfCorner[i] = col[i] + (target[i]-col[i])*0.3195
	}
	closeTo(t, "mlPeripheryGrade(centre, amount 0.5)", half(centre), halfCentre, 1e-4)
	closeTo(t, "mlPeripheryGrade(corner, amount 0.5)", half(corner), halfCorner, 1e-4)
	if dist(atCorner, col) <= 3*dist(atCentre, col) {
		t.Errorf("corner moved %v, centre moved %v: the periphery should move much more", dist(atCorner, col), dist(atCentre, col))
	}
	if dist(atCorner, target) >= dist(col2val(col), target) {
		t.Errorf("corner %v did not move toward %v", atCorner, target)
	}

	// mlEdgeTint: strength 0 is the identity, the centre is unchanged at
	// strength 1, and the corner mixes 0.36 of the way toward tint.
	tinted := []float64{0.2, 0.4, 0.9}
	noStrength := cinemaProbe(t, params, "", "mlEdgeTint(col, uv, 0.0, tint)", env(corner))
	closeTo(t, "mlEdgeTint(strength 0)", noStrength, col, 1e-6)
	edgeCentre := cinemaProbe(t, params, "", "mlEdgeTint(col, uv, 1.0, tint)", env(centre))
	closeTo(t, "mlEdgeTint(centre)", edgeCentre, col, 1e-6)
	edgeCorner := cinemaProbe(t, params, "", "mlEdgeTint(col, uv, 1.0, tint)", env(corner))
	wantEdge := make([]float64, 3)
	for i := range col {
		wantEdge[i] = col[i] + (tinted[i]-col[i])*0.36
	}
	closeTo(t, "mlEdgeTint(corner)", edgeCorner, wantEdge, 1e-5)
	if dist(edgeCorner, tinted) >= dist(col2val(col), tinted) {
		t.Errorf("edge pixel %v did not move toward %v", edgeCorner, tinted)
	}

	// Cloth sheen with occlusion 0.5: base * 0.5 + sheen * (0.8^3 * 0.5).
	sheen := cinemaProbe(t, "", "", "mlClothSheen(vec3f(0.4, 0.05, 0.08), vec3f(0.8, 0.2, 0.25), 0.2, 0.5)", nil)
	g := math.Pow(0.8, 3) * 0.5
	closeTo(t, "mlClothSheen", sheen, []float64{0.4*0.5 + 0.8*g, 0.05*0.5 + 0.2*g, 0.08*0.5 + 0.25*g}, 1e-4)
	// Occlusion is clamped to [0.2, 1].
	floor := cinemaProbe(t, "", "", "mlClothSheen(vec3f(1.0, 1.0, 1.0), vec3f(0.0, 0.0, 0.0), 1.0, 0.0)", nil)
	closeTo(t, "mlClothSheen(occlusion 0)", floor, []float64{0.2, 0.2, 0.2}, 1e-6)
}

func col2val(c []float64) val { return val(c) }

func TestCinemaFilteredLines(t *testing.T) {
	const params = "    param x : float\n    param h : float\n    param w : float"
	pulse := func(x, h, w float64) float64 {
		return cinemaProbe(t, params, "", "vec3f(mlFilteredPulse(x, h, w), 0.0, 0.0)", map[string]val{"x": {x}, "h": {h}, "w": {w}}).at(0)
	}
	lines := func(x, h, w float64) float64 {
		return cinemaProbe(t, params, "", "vec3f(mlFilteredLines(x, h, w), 0.0, 0.0)", map[string]val{"x": {x}, "h": {h}, "w": {w}}).at(0)
	}
	near := func(name string, got, want, tol float64) {
		t.Helper()
		if math.Abs(got-want) > tol {
			t.Errorf("%s = %v, want %v (tolerance %g)", name, got, want, tol)
		}
	}

	// One line: full inside, half on its edge, empty outside.
	near("pulse inside a wide line", pulse(0, 0.1, 0.01), 1, 1e-4)
	near("pulse on the line's edge", pulse(0.1, 0.1, 0.02), 0.5, 1e-3)
	near("pulse outside the line", pulse(1, 0.1, 0.1), 0, 1e-4)
	// A line thinner than the pixel covers its share of the pixel, wherever
	// in the pixel it falls: this is what stops dashes.
	near("pulse of a thin line at the pixel's middle", pulse(0, 0.01, 0.1), 0.2, 1e-3)
	near("pulse of a thin line off the pixel's middle", pulse(0.03, 0.01, 0.1), 0.2, 1e-3)

	// A row of lines: one on every whole number, the same in every period.
	near("lines on a line", lines(3, 0.05, 0.01), 1, 1e-3)
	near("lines between two lines", lines(3.5, 0.05, 0.01), 0, 1e-3)
	near("lines on a line's edge", lines(2.95, 0.05, 0.02), 0.5, 2e-3)
	near("lines one period on", lines(7.3, 0.05, 0.2)-lines(0.3, 0.05, 0.2), 0, 2e-3)
	// With many lines in one pixel the cover is the row's mean, 2 * halfWidth,
	// at any position: a point sample would return 0 or 1 here.
	for _, x := range []float64{0, 0.13, 0.5, 2.71} {
		near(fmt.Sprintf("lines far away at x=%v", x), lines(x, 0.05, 40), 0.1, 3e-3)
	}
	// A groove's two walls: +1 past the middle, -1 before it, 0 in the middle
	// and between grooves, and 0 everywhere once a pixel holds whole grooves.
	grooves := func(x, w float64) float64 {
		return cinemaProbe(t, params, "", "vec3f(mlFilteredGrooves(x, 0.01, 0.03, w) * 0.5 + 0.5, 0.0, 0.0)", map[string]val{"x": {x}, "h": {0}, "w": {w}}).at(0)*2 - 1
	}
	near("grooves on the far wall", grooves(5.02, 0.001), 1, 2e-3)
	near("grooves on the near wall", grooves(4.98, 0.001), -1, 2e-3)
	near("grooves in the middle", grooves(5, 0.001), 0, 2e-3)
	near("grooves between two grooves", grooves(5.4, 0.001), 0, 2e-3)
	for _, x := range []float64{0.02, 0.37, 0.98, 3.3} {
		near(fmt.Sprintf("grooves far away at x=%v", x), grooves(x, 40), 0, 3e-3)
	}

	// The cover averaged across one pixel-wide step equals the mean cover.
	sum := 0.0
	for i := 0; i < 50; i++ {
		sum += lines(float64(i)/50, 0.05, 0.3)
	}
	near("mean of lines over one period", sum/50, 0.1, 2e-3)
}

func TestCinemaPatternsCompile(t *testing.T) {
	// The anti-aliased patterns use screen-space derivatives, which the CPU
	// evaluator does not model. Check that each compiles with its documented
	// signature in a color material; TestEveryHelperConformsAcrossTargets
	// validates the emitted source on every target.
	src := `material Patterns {
    param uv : vec2
    surface(geo) -> color {
        let a = mlWeaveAA(uv, 40.0)
        let b = mlTwillAA(uv, 30.0)
        let c = mlHerringboneAA(uv, 20.0)
        let d = mlBrushedGrainAA(uv, 64.0, 8.0)
        let e = mlLineAA(uv.x - 0.5, 0.01) + mlLinesAA(uv.y * 8.0, 0.05) + mlGroovesAA(uv.x * 8.0, 0.01, 0.03)
        return vec3f(a, b, c) * d + vec3f(e, e, e)
    }
}`
	if _, err := Compile([]byte(src), selena.CompileOptions{Targets: []selena.Target{}}, Cinema); err != nil {
		t.Fatal(err)
	}
}

func TestCinemaLUTStripUVMath(t *testing.T) {
	const p = "    param c : vec3"
	uv0Zero := cinemaProbe(t, p, "", "vec3f(mlLUTStripSlice0UV(c, 16.0), mlLUTStripMix(c, 16.0))", map[string]val{"c": {0, 0, 0}})
	closeTo(t, "lut(0,0,0)", uv0Zero, []float64{0.5 / 256.0, 0.5 / 16.0, 0}, 1e-6)

	uv0One := cinemaProbe(t, p, "", "vec3f(mlLUTStripSlice0UV(c, 16.0), mlLUTStripMix(c, 16.0))", map[string]val{"c": {1, 1, 1}})
	closeTo(t, "lut0(1,1,1)", uv0One, []float64{(15.0*16.0 + 15.5) / 256.0, 15.5 / 16.0, 0}, 1e-6)

	uv1One := cinemaProbe(t, p, "", "vec3f(mlLUTStripSlice1UV(c, 16.0), mlLUTStripMix(c, 16.0))", map[string]val{"c": {1, 1, 1}})
	closeTo(t, "lut1(1,1,1)", uv1One, []float64{(15.0*16.0 + 15.5) / 256.0, 15.5 / 16.0, 0}, 1e-6)

	uv0Mid := cinemaProbe(t, p, "", "vec3f(mlLUTStripSlice0UV(c, 16.0), mlLUTStripMix(c, 16.0))", map[string]val{"c": {0, 0.5, 0.5}})
	closeTo(t, "lut0(0,0.5,0.5)", uv0Mid, []float64{(7.0*16.0 + 0.5) / 256.0, (0.5 + 0.5*15.0) / 16.0, 0.5}, 1e-6)

	uv1Mid := cinemaProbe(t, p, "", "vec3f(mlLUTStripSlice1UV(c, 16.0), mlLUTStripMix(c, 16.0))", map[string]val{"c": {0, 0.5, 0.5}})
	closeTo(t, "lut1(0,0.5,0.5)", uv1Mid, []float64{(8.0*16.0 + 0.5) / 256.0, (0.5 + 0.5*15.0) / 16.0, 0.5}, 1e-6)
}
