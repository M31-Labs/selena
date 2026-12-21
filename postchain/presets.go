package postchain

// PresetCinematic combines bloom, volumetric light, lens color separation,
// flare, grain, and a display-referred tone curve.
var PresetCinematic = NewChain().Add(PassSpec{Kind: Bloom}).Add(PassSpec{Kind: GodRays}).Add(PassSpec{Kind: ChromaticAberration}).Add(PassSpec{Kind: LensFlare}).Add(PassSpec{Kind: FilmGrain}).Add(PassSpec{Kind: AgXToneMap})

// PresetDreamyBloom softens highlights with bloom and subtle chromatic/grain detail.
var PresetDreamyBloom = NewChain().Add(PassSpec{Kind: Bloom}).Add(PassSpec{Kind: ChromaticAberration}).Add(PassSpec{Kind: FilmGrain})

// PresetRetroCRT recreates analog color fringing, scanlines, and film noise.
var PresetRetroCRT = NewChain().Add(PassSpec{Kind: ChromaticAberration}).Add(PassSpec{Kind: CRTScanline}).Add(PassSpec{Kind: FilmGrain})

// PresetPainterlyKuwahara applies painterly filtering followed by tone mapping.
var PresetPainterlyKuwahara = NewChain().Add(PassSpec{Kind: Kuwahara}).Add(PassSpec{Kind: AgXToneMap})

// PresetUnderwaterCaustics combines depth-aware light rays and caustic color motion.
var PresetUnderwaterCaustics = NewChain().Add(PassSpec{Kind: GodRays}).Add(PassSpec{Kind: UnderwaterCaustics}).Add(PassSpec{Kind: Bloom})

// PresetNoirHighContrast applies monochrome-like texture and a strong contrast curve.
var PresetNoirHighContrast = NewChain().Add(PassSpec{Kind: Kuwahara}).Add(PassSpec{Kind: FilmGrain}).Add(PassSpec{Kind: CRTScanline}).Add(PassSpec{Kind: AgXToneMap})

// Presets returns defensive copies of all six built-in chains in stable order.
func Presets() map[string]Chain {
	return map[string]Chain{
		"Cinematic":          PresetCinematic,
		"DreamyBloom":        PresetDreamyBloom,
		"RetroCRT":           PresetRetroCRT,
		"PainterlyKuwahara":  PresetPainterlyKuwahara,
		"UnderwaterCaustics": PresetUnderwaterCaustics,
		"NoirHighContrast":   PresetNoirHighContrast,
	}
}
