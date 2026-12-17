package materiallib

import (
	"testing"

	"m31labs.dev/selena"
)

// TestWave7HelpersCompileAcrossTargets keeps the new Wave 7 helpers reachable
// in one shader so each backend validates their generated code, including the
// explicit-gradient texture sampling paths.
func TestWave7HelpersCompileAcrossTargets(t *testing.T) {
	source := []byte(`material Wave7 {
param base : vec3 = vec3f(0.5, 0.3, 0.2)
param n : vec3 = vec3f(0.2, 0.4, 0.9)
param p : vec3 = vec3f(0.3, 0.5, 0.7)
param uv : vec2 = vec2f(0.25, 0.75)
param roughness : float = 0.35
param ao : float = 0.8
param metallic : float = 0.6
param nv : float = 0.7
param density : float = 0.4
param cosTheta : float = 0.5
param sigma : float = 1.2
param fogFactor : float = 0.3
param phase : float = 0.8
param weights : vec4 = vec4f(0.2, 0.3, 0.1, 0.4)
param heights : vec4 = vec4f(0.3, 0.6, 0.2, 0.4)
param tex : texture2d
param env : texture2d
surface(geo) -> color {
    let visibility = mlGGXVisibilityFast(nv, nv, roughness)
    let occlusion = mlSpecularOcclusion(nv, ao, roughness)
    let ibl = mlIBLSplitSum(base, roughness, metallic, nv, ao, base, base)
    let biplanar = mlBiplanarNormalGrad(tex, p, n, 2.0, 4.0, 0.8)
    let splat = mlSplat4Height(weights, heights, 0.2)
    let stochastic = mlSampleStochasticNormalGrad(tex, uv, 0.7)
    let valueNoise = mlValueNoise3Fast(p)
    let worley = mlWorley2Fast(uv)
    let powder = mlBeerPowder(density, cosTheta, sigma)
    let aerial = mlAerialPerspective(base, base, fogFactor, phase)
    let linear = mlSRGBToLinear(base)
    let sampled = sample(env, uv).rgb
    return rgb(ibl.r + biplanar.x + stochastic.x + splat.x + visibility + occlusion + valueNoise + worley.x + powder + aerial.r + linear.r + sampled.r,
               ibl.g + biplanar.y + stochastic.y + splat.y + worley.y + aerial.g + linear.g + sampled.g,
               ibl.b + biplanar.z + stochastic.z + splat.z + valueNoise + aerial.b + linear.b + sampled.b)
}}`)

	res, err := Compile(source, selena.CompileOptions{Targets: selena.AllTargets()}, BRDF, Cinema, LightingPBR, Procedural, Sky, Surface)
	if err != nil {
		t.Fatal(err)
	}
	validateArtifacts(t, res)
}
