package materiallib

// NoiseNextGen provides 3D simplex/cellular noise, curl, warping, triplanar
// weights, caustics and displaced-height normal helpers.
const NoiseNextGen Module = "noise_nextgen"

// SDFArt provides 3D signed-distance primitives, domain transforms, smooth
// booleans, ambient occlusion and soft-shadow estimators.
const SDFArt Module = "sdf_art"

// Stylized provides toon, holographic, halftone, hatch and painterly shading.
const Stylized Module = "stylized"

// StudioIBL provides asset-free procedural studio, sunset, neon and gallery
// environment evaluators.
const StudioIBL Module = "studio_ibl"

// PBRSurface provides composable wrappers for Selena's typed Surface pipeline.
const PBRSurface Module = "pbr_surface"

// CreativeModules returns the opt-in creative-beauty and PBR surface packs.
func CreativeModules() []Module {
	return []Module{NoiseNextGen, SDFArt, Stylized, StudioIBL, PBRSurface}
}
