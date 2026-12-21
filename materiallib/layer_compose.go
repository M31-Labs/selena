package materiallib

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// LayerBlendMode selects how a material layer receives coverage in a stack.
type LayerBlendMode string

const (
	// LayerBlendHeight uses relative layer heights and softness.
	LayerBlendHeight LayerBlendMode = "height"
	// LayerBlendEdgeWear uses the curvature/slope edge-wear mask.
	LayerBlendEdgeWear LayerBlendMode = "edge_wear"
	// LayerBlendAccumulation uses the environmental accumulation mask.
	LayerBlendAccumulation LayerBlendMode = "accumulation"
	// LayerBlendWetness uses a puddle/wetness surface.
	LayerBlendWetness LayerBlendMode = "wetness"

	// LayerBlendMode-prefixed aliases make enum use explicit at call sites.
	LayerBlendModeHeight       = LayerBlendHeight
	LayerBlendModeEdgeWear     = LayerBlendEdgeWear
	LayerBlendModeAccumulation = LayerBlendAccumulation
	LayerBlendModeWetness      = LayerBlendWetness
)

// MaterialLayerSpec describes one sampled material contribution. Color is the
// Selena parameter identifier holding its color; an identifier derived from
// Name is used when Color is empty. Height and Weight are normalized controls.
type MaterialLayerSpec struct {
	Name      string
	Color     string
	BlendMode LayerBlendMode
	Height    float64
	Weight    float64
	Roughness float64
	Metallic  float64
	Softness  float64
}

// LayerStackSpec describes a base plus up to three composable material layers.
// If Base is omitted, the first item in Layers is treated as the base. The
// remaining layers occupy the edge-wear, environmental, and wetness slots.
type LayerStackSpec struct {
	Name               string
	Base               MaterialLayerSpec
	Layers             []MaterialLayerSpec
	Softness           float64
	Clearcoat          float64
	ClearcoatRoughness float64
}

// LayerV2 identifies the bundled next-generation layer helper module.
const LayerV2 Module = "layers_v2"

// LayerV2Source returns the embedded Selena source for the next-generation
// layer helpers. It is the source registered by the standard material library.
func LayerV2Source() ([]byte, error) {
	return Source(LayerV2)
}

// Validate checks that a stack can be represented by the four-slot compositor
// and that every normalized material control lies in its supported range.
func (spec LayerStackSpec) Validate() error {
	_, layers, err := normalizeLayerStack(spec)
	if err != nil {
		return err
	}
	return validateLayerStackControls(spec, layers)
}

// ComposeLayerStackSEL emits a deterministic Selena material which builds the
// configured layer surfaces and routes them through the layers_v2 helpers.
// Each layer color is exposed as a generated color parameter.
func ComposeLayerStackSEL(spec LayerStackSpec) (string, error) {
	name, layers, err := normalizeLayerStack(spec)
	if err != nil {
		return "", err
	}
	if err := validateLayerStackControls(spec, layers); err != nil {
		return "", err
	}

	roles := [3]*normalizedLayer{}
	for index := 1; index < len(layers); index++ {
		layer := &layers[index]
		mode := layer.BlendMode
		if mode == "" {
			switch index {
			case 1:
				mode = LayerBlendEdgeWear
			case 2:
				mode = LayerBlendAccumulation
			default:
				mode = LayerBlendWetness
			}
		}
		layer.BlendMode = mode
		switch mode {
		case LayerBlendHeight, LayerBlendEdgeWear:
			roles[0] = layer
		case LayerBlendAccumulation:
			roles[1] = layer
		case LayerBlendWetness:
			roles[2] = layer
		}
	}

	var out strings.Builder
	fmt.Fprintf(&out, "material %s {\n", name)
	for _, layer := range layers {
		fmt.Fprintf(&out, "    param %s : color\n", layer.Color)
	}
	out.WriteString("    surface(geo) -> Surface {\n")
	fmt.Fprintf(&out, "        let baseLayer = pbr(%s, %s, %s)\n",
		layers[0].Color, selFloat(layers[0].Roughness), selFloat(layers[0].Metallic))
	fmt.Fprintf(&out, "        let edgeLayer = %s\n", surfaceExpr(roles[0], layers[0]))
	fmt.Fprintf(&out, "        let accumulationLayer = %s\n", surfaceExpr(roles[1], layers[0]))
	fmt.Fprintf(&out, "        let wetLayer = %s\n", wetSurfaceExpr(roles[2], layers[0]))

	softness := spec.Softness
	if softness == 0.0 {
		softness = 0.2
	}
	edgeMask := "0.0"
	if layer := roles[0]; layer != nil {
		layerSoftness := effectiveSoftness(layer.Softness, softness)
		if layer.BlendMode == LayerBlendHeight {
			edgeMask = fmt.Sprintf("mlLayerV2HeightMask(%s, %s, %s, %s)",
				selFloat(layers[0].Height), selFloat(layer.Height), selFloat(layer.Weight), selFloat(layerSoftness))
		} else {
			edgeMask = fmt.Sprintf("mlLayerV2EdgeWear(geo.worldNormal, vec3f(0.0, 1.0, 0.0), %s, %s, %s)",
				selFloat(layer.Height), selFloat(layer.Weight), selFloat(layerSoftness))
		}
	}
	accumulationMask := "0.0"
	if layer := roles[1]; layer != nil {
		accumulationMask = fmt.Sprintf("mlLayerV2Accumulation(geo.worldNormal, vec3f(0.0, 1.0, 0.0), geo.worldPos.y, 0.0, 1.0, 0.0, %s, %s, %s)",
			selFloat(layer.Height), selFloat(layer.Weight), selFloat(effectiveSoftness(layer.Softness, softness)))
	}
	wetMask := "0.0"
	if roles[2] != nil {
		wetMask = selFloat(roles[2].Weight)
	}
	fmt.Fprintf(&out, "        let edgeMask = %s\n", edgeMask)
	fmt.Fprintf(&out, "        let accumulationMask = %s\n", accumulationMask)
	fmt.Fprintf(&out, "        let wetMask = %s\n", wetMask)
	fmt.Fprintf(&out, "        return mlLayerV2Compose4(baseLayer, edgeLayer, accumulationLayer, wetLayer, edgeMask, accumulationMask, wetMask, %s, %s)\n",
		selFloat(spec.Clearcoat), selFloat(spec.ClearcoatRoughness))
	out.WriteString("    }\n}\n")
	return out.String(), nil
}

type normalizedLayer struct {
	MaterialLayerSpec
}

func normalizeLayerStack(spec LayerStackSpec) (string, []normalizedLayer, error) {
	name := spec.Name
	if name == "" {
		name = "LayerStack"
	}
	if !validSELIdentifier(name) {
		return "", nil, fmt.Errorf("invalid layer stack name %q", name)
	}

	layers := make([]MaterialLayerSpec, 0, 4)
	if hasLayerSpec(spec.Base) {
		layers = append(layers, spec.Base)
	}
	layers = append(layers, spec.Layers...)
	if !hasLayerSpec(spec.Base) && len(spec.Layers) > 0 {
		layers = append([]MaterialLayerSpec(nil), spec.Layers...)
	}
	if len(layers) == 0 {
		return "", nil, fmt.Errorf("layer stack must contain a base layer")
	}
	if len(layers) > 4 {
		return "", nil, fmt.Errorf("layer stack has %d layers; at most 4 are supported", len(layers))
	}

	resolved := make([]normalizedLayer, len(layers))
	layerNames := map[string]bool{}
	colorNames := map[string]bool{}
	modeSlots := map[string]bool{}
	for index, layer := range layers {
		if layer.Name == "" {
			switch index {
			case 0:
				layer.Name = "base"
			case 1:
				layer.Name = "edgeWear"
			case 2:
				layer.Name = "accumulation"
			default:
				layer.Name = "wetness"
			}
		}
		if !validSELIdentifier(layer.Name) {
			return "", nil, fmt.Errorf("invalid layer name %q", layer.Name)
		}
		if layerNames[layer.Name] {
			return "", nil, fmt.Errorf("duplicate layer name %q", layer.Name)
		}
		layerNames[layer.Name] = true
		if layer.Color == "" {
			layer.Color = layer.Name + "Color"
		}
		if !validSELIdentifier(layer.Color) {
			return "", nil, fmt.Errorf("invalid color parameter name %q for layer %q", layer.Color, layer.Name)
		}
		if colorNames[layer.Color] {
			return "", nil, fmt.Errorf("duplicate layer color parameter %q", layer.Color)
		}
		colorNames[layer.Color] = true
		if layer.BlendMode != "" {
			switch layer.BlendMode {
			case LayerBlendHeight, LayerBlendEdgeWear, LayerBlendAccumulation, LayerBlendWetness:
			default:
				return "", nil, fmt.Errorf("layer %q has unknown blend mode %q", layer.Name, layer.BlendMode)
			}
		}
		if index == 0 && layer.BlendMode != "" {
			return "", nil, fmt.Errorf("base layer %q cannot have a blend mode", layer.Name)
		}
		if index > 0 {
			mode := layer.BlendMode
			if mode == "" {
				switch index {
				case 1:
					mode = LayerBlendEdgeWear
				case 2:
					mode = LayerBlendAccumulation
				default:
					mode = LayerBlendWetness
				}
			}
			slot := string(mode)
			if mode == LayerBlendHeight {
				slot = string(LayerBlendEdgeWear)
			}
			if modeSlots[slot] {
				return "", nil, fmt.Errorf("multiple layers target the %q blend slot", slot)
			}
			modeSlots[slot] = true
		}
		resolved[index] = normalizedLayer{MaterialLayerSpec: layer}
	}
	return name, resolved, nil
}

func validateLayerStackControls(spec LayerStackSpec, layers []normalizedLayer) error {
	if err := validateUnit("stack softness", spec.Softness); err != nil {
		return err
	}
	if err := validateUnit("clearcoat", spec.Clearcoat); err != nil {
		return err
	}
	if err := validateUnit("clearcoat roughness", spec.ClearcoatRoughness); err != nil {
		return err
	}
	for _, layer := range layers {
		label := layer.Name
		if err := validateUnit(label+" roughness", layer.Roughness); err != nil {
			return err
		}
		if err := validateUnit(label+" metallic", layer.Metallic); err != nil {
			return err
		}
		if err := validateUnit(label+" height", layer.Height); err != nil {
			return err
		}
		if err := validateUnit(label+" weight", layer.Weight); err != nil {
			return err
		}
		if err := validateUnit(label+" softness", layer.Softness); err != nil {
			return err
		}
	}
	return nil
}

func validateUnit(name string, value float64) error {
	if math.IsNaN(value) || math.IsInf(value, 0) || value < 0.0 || value > 1.0 {
		return fmt.Errorf("%s must be in the range 0.0..1.0, got %v", name, value)
	}
	return nil
}

func hasLayerSpec(layer MaterialLayerSpec) bool {
	return layer.Name != "" || layer.Color != "" || layer.BlendMode != "" ||
		layer.Height != 0.0 || layer.Weight != 0.0 || layer.Roughness != 0.0 ||
		layer.Metallic != 0.0 || layer.Softness != 0.0
}

func validSELIdentifier(name string) bool {
	if name == "" || !isIdentifierStart(name[0]) {
		return false
	}
	for index := 1; index < len(name); index++ {
		if !isIdentifierContinue(name[index]) {
			return false
		}
	}
	switch name {
	case "fn", "let", "param", "material", "surface", "if", "else", "return", "true", "false", "for", "while", "struct", "type":
		return false
	}
	return true
}

func isIdentifierStart(value byte) bool {
	return value == '_' || value >= 'a' && value <= 'z' || value >= 'A' && value <= 'Z'
}

func isIdentifierContinue(value byte) bool {
	return isIdentifierStart(value) || value >= '0' && value <= '9'
}

func effectiveSoftness(layer, stack float64) float64 {
	if layer > 0.0 {
		return layer
	}
	if stack > 0.0 {
		return stack
	}
	return 0.2
}

func surfaceExpr(layer *normalizedLayer, base normalizedLayer) string {
	if layer == nil {
		return "baseLayer"
	}
	return fmt.Sprintf("pbr(%s, %s, %s)", layer.Color, selFloat(layer.Roughness), selFloat(layer.Metallic))
}

func wetSurfaceExpr(layer *normalizedLayer, base normalizedLayer) string {
	if layer == nil {
		return "baseLayer"
	}
	return fmt.Sprintf("mlLayerV2WetPuddle(%s, %s, %s, %s)",
		layer.Color, selFloat(layer.Roughness), selFloat(layer.Metallic), selFloat(layer.Weight))
}

func selFloat(value float64) string {
	text := strconv.FormatFloat(value, 'f', -1, 64)
	if !strings.Contains(text, ".") {
		text += ".0"
	}
	return text
}
