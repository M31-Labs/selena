package artifact

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"sort"

	"m31labs.dev/selena/bindings"
	"m31labs.dev/selena/result"
)

// Artifact is the complete compiled artifact-file representation consumed by
// the pipeline manifest builder.
type Artifact = File

// PipelineManifestVersion is the current canonical pipeline manifest format.
const PipelineManifestVersion = 1

// PipelineManifest is a deterministic list of shaders and binding layouts that
// a renderer can use to prepare pipelines before they are first needed.
type PipelineManifest struct {
	Version int                     `json:"version"`
	Entries []PipelineManifestEntry `json:"entries"`
}

// PipelineManifestEntry describes one material shader stage and target. WGSL
// and Metal modules that contain multiple entry points use the "module" stage;
// GLSL and GLES outputs are recorded separately as vertex and fragment stages.
type PipelineManifestEntry struct {
	Material                   string            `json:"material"`
	Stage                      string            `json:"stage"`
	Target                     result.Target     `json:"target"`
	ShaderSHA256               string            `json:"shaderSHA256"`
	SpecializationConstants    map[string]string `json:"specializationConstants"`
	RequiredWebGPUCapabilities []string          `json:"requiredWebGPUCapabilities"`
	RequiredMetalCapabilities  []string          `json:"requiredMetalCapabilities"`
	BindGroupLayoutSHA256      string            `json:"bindGroupLayoutSHA256"`
}

// BuildPipelineManifest creates warmup entries from a decoded artifact file.
// Artifact schema v1 has no specialization-constant or capability metadata, so
// these fields are empty until that metadata is recorded by the artifact format.
func BuildPipelineManifest(art Artifact) (PipelineManifest, error) {
	if err := art.Validate(); err != nil {
		return PipelineManifest{}, fmt.Errorf("build pipeline manifest: %w", err)
	}

	manifest := PipelineManifest{Version: PipelineManifestVersion, Entries: make([]PipelineManifestEntry, 0)}
	for _, material := range art.Materials {
		layoutSHA, err := bindGroupLayoutSHA256(material.Layout)
		if err != nil {
			return PipelineManifest{}, fmt.Errorf("build pipeline manifest for material %q layout: %w", material.Name, err)
		}
		seenTargets := make(map[result.Target]struct{}, len(material.Shaders))
		for _, shader := range material.Shaders {
			if _, exists := seenTargets[shader.Target]; exists {
				return PipelineManifest{}, fmt.Errorf("build pipeline manifest for material %q: duplicate %q shader", material.Name, shader.Target)
			}
			seenTargets[shader.Target] = struct{}{}

			add := func(stage, source string) error {
				if source == "" {
					return fmt.Errorf("build pipeline manifest for material %q target %q: empty %s shader", material.Name, shader.Target, stage)
				}
				manifest.Entries = append(manifest.Entries, PipelineManifestEntry{
					Material:                   material.Name,
					Stage:                      stage,
					Target:                     shader.Target,
					ShaderSHA256:               Hash([]byte(source)),
					SpecializationConstants:    map[string]string{},
					RequiredWebGPUCapabilities: []string{},
					RequiredMetalCapabilities:  []string{},
					BindGroupLayoutSHA256:      layoutSHA,
				})
				return nil
			}

			switch shader.Target {
			case result.TargetWGSL, result.TargetMetal:
				if err := add("module", shader.Source); err != nil {
					return PipelineManifest{}, err
				}
			case result.TargetGLSL, result.TargetGLES:
				if err := add("vertex", shader.Vertex); err != nil {
					return PipelineManifest{}, err
				}
				if err := add("fragment", shader.Fragment); err != nil {
					return PipelineManifest{}, err
				}
			default:
				return PipelineManifest{}, fmt.Errorf("build pipeline manifest for material %q: unsupported target %q", material.Name, shader.Target)
			}

			if shader.SpecularMRT != nil {
				stage := "module-specularMRT"
				source := shader.SpecularMRT.Source
				if shader.Target == result.TargetGLSL || shader.Target == result.TargetGLES {
					stage = "fragment-specularMRT"
					source = shader.SpecularMRT.Fragment
				}
				if err := add(stage, source); err != nil {
					return PipelineManifest{}, err
				}
			}
		}
	}
	return canonicalPipelineManifest(manifest), nil
}

// Marshal returns the canonical compact JSON encoding of m.
func (m PipelineManifest) Marshal() ([]byte, error) {
	return json.Marshal(m)
}

// MarshalJSON implements json.Marshaler and always emits canonical JSON.
func (m PipelineManifest) MarshalJSON() ([]byte, error) {
	canonical := canonicalPipelineManifest(m)
	if err := validatePipelineManifest(canonical); err != nil {
		return nil, err
	}
	type plain PipelineManifest
	return json.Marshal(plain(canonical))
}

// UnmarshalPipelineManifest decodes and validates a canonical pipeline
// manifest. Input ordering is accepted but the returned value is normalized.
func UnmarshalPipelineManifest(data []byte) (PipelineManifest, error) {
	var manifest PipelineManifest
	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(&manifest); err != nil {
		return PipelineManifest{}, fmt.Errorf("decode pipeline manifest: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			return PipelineManifest{}, errors.New("decode pipeline manifest: trailing JSON value")
		}
		return PipelineManifest{}, fmt.Errorf("decode pipeline manifest: %w", err)
	}
	manifest = canonicalPipelineManifest(manifest)
	if err := validatePipelineManifest(manifest); err != nil {
		return PipelineManifest{}, err
	}
	return manifest, nil
}

// UnmarshalJSON implements json.Unmarshaler and validates the decoded manifest.
func (m *PipelineManifest) UnmarshalJSON(data []byte) error {
	if m == nil {
		return errors.New("decode pipeline manifest: nil receiver")
	}
	type plain PipelineManifest
	var decoded plain
	if err := json.Unmarshal(data, &decoded); err != nil {
		return fmt.Errorf("decode pipeline manifest: %w", err)
	}
	canonical := canonicalPipelineManifest(PipelineManifest(decoded))
	if err := validatePipelineManifest(canonical); err != nil {
		return err
	}
	*m = canonical
	return nil
}

// PipelineManifestChange contains both versions of a changed entry. The entry
// key (material, stage, target) is the same on both sides.
type PipelineManifestChange struct {
	Previous PipelineManifestEntry `json:"previous"`
	Next     PipelineManifestEntry `json:"next"`
}

// PipelineManifestDiff reports changes relevant to pipeline warmup. An entry
// may appear in more than one changed category when multiple properties differ.
type PipelineManifestDiff struct {
	Changed             bool                     `json:"changed"`
	Added               []PipelineManifestEntry  `json:"added"`
	Removed             []PipelineManifestEntry  `json:"removed"`
	ShaderChanged       []PipelineManifestChange `json:"shaderChanged"`
	LayoutChanged       []PipelineManifestChange `json:"layoutChanged"`
	CapabilitiesChanged []PipelineManifestChange `json:"capabilitiesChanged"`
}

// DiffPipelineManifests compares entries by material, stage, and target. All
// returned slices are sorted deterministically by that key.
func DiffPipelineManifests(oldM, newM PipelineManifest) PipelineManifestDiff {
	oldEntries := canonicalPipelineManifest(oldM).Entries
	newEntries := canonicalPipelineManifest(newM).Entries
	oldByKey := pipelineManifestEntryMap(oldEntries)
	newByKey := pipelineManifestEntryMap(newEntries)
	keys := make([]pipelineManifestKey, 0, len(oldByKey)+len(newByKey))
	seen := make(map[pipelineManifestKey]struct{}, len(oldByKey)+len(newByKey))
	for key := range oldByKey {
		seen[key] = struct{}{}
		keys = append(keys, key)
	}
	for key := range newByKey {
		if _, exists := seen[key]; !exists {
			keys = append(keys, key)
		}
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].less(keys[j]) })

	diff := PipelineManifestDiff{
		Added:               make([]PipelineManifestEntry, 0),
		Removed:             make([]PipelineManifestEntry, 0),
		ShaderChanged:       make([]PipelineManifestChange, 0),
		LayoutChanged:       make([]PipelineManifestChange, 0),
		CapabilitiesChanged: make([]PipelineManifestChange, 0),
	}
	for _, key := range keys {
		oldEntry, hadOld := oldByKey[key]
		newEntry, hasNew := newByKey[key]
		switch {
		case !hadOld:
			diff.Added = append(diff.Added, newEntry)
			diff.Changed = true
		case !hasNew:
			diff.Removed = append(diff.Removed, oldEntry)
			diff.Changed = true
		default:
			change := PipelineManifestChange{Previous: oldEntry, Next: newEntry}
			if oldEntry.ShaderSHA256 != newEntry.ShaderSHA256 || !reflect.DeepEqual(oldEntry.SpecializationConstants, newEntry.SpecializationConstants) {
				diff.ShaderChanged = append(diff.ShaderChanged, change)
				diff.Changed = true
			}
			if oldEntry.BindGroupLayoutSHA256 != newEntry.BindGroupLayoutSHA256 {
				diff.LayoutChanged = append(diff.LayoutChanged, change)
				diff.Changed = true
			}
			if !reflect.DeepEqual(oldEntry.RequiredWebGPUCapabilities, newEntry.RequiredWebGPUCapabilities) || !reflect.DeepEqual(oldEntry.RequiredMetalCapabilities, newEntry.RequiredMetalCapabilities) {
				diff.CapabilitiesChanged = append(diff.CapabilitiesChanged, change)
				diff.Changed = true
			}
		}
	}
	return diff
}

type pipelineManifestKey struct {
	material string
	stage    string
	target   result.Target
}

func (k pipelineManifestKey) less(other pipelineManifestKey) bool {
	if k.material != other.material {
		return k.material < other.material
	}
	if k.stage != other.stage {
		return k.stage < other.stage
	}
	return k.target < other.target
}

func pipelineManifestEntryMap(entries []PipelineManifestEntry) map[pipelineManifestKey]PipelineManifestEntry {
	out := make(map[pipelineManifestKey]PipelineManifestEntry, len(entries))
	for _, entry := range entries {
		out[pipelineManifestKey{material: entry.Material, stage: entry.Stage, target: entry.Target}] = entry
	}
	return out
}

func canonicalPipelineManifest(manifest PipelineManifest) PipelineManifest {
	if manifest.Entries == nil {
		manifest.Entries = make([]PipelineManifestEntry, 0)
	}
	for i := range manifest.Entries {
		entry := &manifest.Entries[i]
		if entry.SpecializationConstants == nil {
			entry.SpecializationConstants = make(map[string]string)
		}
		entry.RequiredWebGPUCapabilities = sortedUniqueStrings(entry.RequiredWebGPUCapabilities)
		entry.RequiredMetalCapabilities = sortedUniqueStrings(entry.RequiredMetalCapabilities)
	}
	sort.Slice(manifest.Entries, func(i, j int) bool {
		a, b := manifest.Entries[i], manifest.Entries[j]
		ka := pipelineManifestKey{material: a.Material, stage: a.Stage, target: a.Target}
		kb := pipelineManifestKey{material: b.Material, stage: b.Stage, target: b.Target}
		if ka != kb {
			return ka.less(kb)
		}
		if a.ShaderSHA256 != b.ShaderSHA256 {
			return a.ShaderSHA256 < b.ShaderSHA256
		}
		return a.BindGroupLayoutSHA256 < b.BindGroupLayoutSHA256
	})
	return manifest
}

func sortedUniqueStrings(values []string) []string {
	if len(values) == 0 {
		return make([]string, 0)
	}
	out := append([]string(nil), values...)
	sort.Strings(out)
	unique := out[:0]
	for _, value := range out {
		if len(unique) == 0 || unique[len(unique)-1] != value {
			unique = append(unique, value)
		}
	}
	return unique
}

func validatePipelineManifest(manifest PipelineManifest) error {
	if manifest.Version != PipelineManifestVersion {
		return fmt.Errorf("pipeline manifest: version %d, want %d", manifest.Version, PipelineManifestVersion)
	}
	seen := make(map[pipelineManifestKey]struct{}, len(manifest.Entries))
	for i, entry := range manifest.Entries {
		if entry.Material == "" || entry.Stage == "" || entry.Target == "" {
			return fmt.Errorf("pipeline manifest: entry %d must have material, stage, and target", i)
		}
		key := pipelineManifestKey{material: entry.Material, stage: entry.Stage, target: entry.Target}
		if _, exists := seen[key]; exists {
			return fmt.Errorf("pipeline manifest: duplicate entry for material %q stage %q target %q", entry.Material, entry.Stage, entry.Target)
		}
		seen[key] = struct{}{}
		if err := validateSHA256(entry.ShaderSHA256); err != nil {
			return fmt.Errorf("pipeline manifest: entry %d shader sha256: %w", i, err)
		}
		if err := validateSHA256(entry.BindGroupLayoutSHA256); err != nil {
			return fmt.Errorf("pipeline manifest: entry %d bind-group layout sha256: %w", i, err)
		}
		for _, value := range entry.SpecializationConstants {
			if value == "" {
				return fmt.Errorf("pipeline manifest: entry %d has an empty specialization constant value", i)
			}
		}
		for _, capability := range append(append([]string(nil), entry.RequiredWebGPUCapabilities...), entry.RequiredMetalCapabilities...) {
			if capability == "" {
				return fmt.Errorf("pipeline manifest: entry %d has an empty required capability", i)
			}
		}
	}
	return nil
}

func validateSHA256(value string) error {
	if len(value) != sha256.Size*2 || value != string(bytes.ToLower([]byte(value))) {
		return fmt.Errorf("%q is not 64 lowercase hex digits", value)
	}
	decoded, err := hex.DecodeString(value)
	if err != nil {
		return fmt.Errorf("%q is not 64 lowercase hex digits", value)
	}
	if len(decoded) != sha256.Size {
		return fmt.Errorf("%q is not a SHA-256 digest", value)
	}
	return nil
}

func bindGroupLayoutSHA256(layout bindings.Layout) (string, error) {
	// Material identifies the owner, but is not part of the host binding layout
	// signature. Identical layouts for differently named materials hash alike.
	layout.Material = ""
	data, err := json.Marshal(layout)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}
