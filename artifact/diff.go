package artifact

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"sort"

	"m31labs.dev/selena/result"
)

// ChangeKind describes whether applying a material update requires rebuilding
// its host binding resources.
type ChangeKind string

const (
	// ChangeUnchanged means both its shader sources and binding layout match.
	ChangeUnchanged ChangeKind = "unchanged"
	// ChangeShaderOnly means shaders or their target set changed, but the binding
	// layout did not. Existing bind groups can be reused.
	ChangeShaderOnly ChangeKind = "shader-only"
	// ChangeLayoutBreaking means the binding layout changed, or the material was
	// added or removed. The host must rebuild the affected binding resources.
	ChangeLayoutBreaking ChangeKind = "layout-breaking"
)

// ShaderDigest records the source digests for one target. An empty digest means
// that target was absent from that side of the comparison.
type ShaderDigest struct {
	Target         result.Target `json:"target"`
	PreviousSHA256 string        `json:"previousSHA256,omitempty"`
	NextSHA256     string        `json:"nextSHA256,omitempty"`
}

// MaterialDiff describes changes to one material. Previous and Next indicate
// whether the material exists in each artifact. ChangedShaders contains only
// added, removed, or modified target shaders.
type MaterialDiff struct {
	Name            string          `json:"name"`
	Change          ChangeKind      `json:"change"`
	Previous        bool            `json:"previous"`
	Next            bool            `json:"next"`
	LayoutChanged   bool            `json:"layoutChanged"`
	PreviousTargets []result.Target `json:"previousTargets,omitempty"`
	NextTargets     []result.Target `json:"nextTargets,omitempty"`
	ChangedShaders  []ShaderDigest  `json:"changedShaders,omitempty"`
}

// ArtifactDiff is a deterministic summary of the target and per-material
// differences between two compiled artifacts.
type ArtifactDiff struct {
	Changed         bool            `json:"changed"`
	PreviousTargets []result.Target `json:"previousTargets,omitempty"`
	NextTargets     []result.Target `json:"nextTargets,omitempty"`
	AddedTargets    []result.Target `json:"addedTargets,omitempty"`
	RemovedTargets  []result.Target `json:"removedTargets,omitempty"`
	Materials       []MaterialDiff  `json:"materials"`
}

// Diff compares two artifacts by target set, emitted shader digests, and
// binding layouts. Shader-only changes do not require rebuilding bind groups;
// layout-breaking changes do.
func Diff(prev, next File) ArtifactDiff {
	previousTargets := sortedTargets(prev.Options.Targets)
	nextTargets := sortedTargets(next.Options.Targets)
	previousTargetSet := targetSet(previousTargets)
	nextTargetSet := targetSet(nextTargets)

	diff := ArtifactDiff{
		PreviousTargets: previousTargets,
		NextTargets:     nextTargets,
		AddedTargets:    targetDifference(nextTargetSet, previousTargetSet),
		RemovedTargets:  targetDifference(previousTargetSet, nextTargetSet),
	}
	diff.Changed = len(diff.AddedTargets) != 0 || len(diff.RemovedTargets) != 0

	previousMaterials := materialMap(prev.Materials)
	nextMaterials := materialMap(next.Materials)
	materialNames := make([]string, 0, len(previousMaterials)+len(nextMaterials))
	seen := make(map[string]struct{}, len(previousMaterials)+len(nextMaterials))
	for name := range previousMaterials {
		seen[name] = struct{}{}
		materialNames = append(materialNames, name)
	}
	for name := range nextMaterials {
		if _, exists := seen[name]; !exists {
			materialNames = append(materialNames, name)
		}
	}
	sort.Strings(materialNames)

	diff.Materials = make([]MaterialDiff, 0, len(materialNames))
	for _, name := range materialNames {
		previous, hadPrevious := previousMaterials[name]
		next, hasNext := nextMaterials[name]
		materialDiff := MaterialDiff{
			Name:     name,
			Previous: hadPrevious,
			Next:     hasNext,
			Change:   ChangeUnchanged,
		}
		previousShaders := map[result.Target]string(nil)
		nextShaders := map[result.Target]string(nil)
		if hadPrevious {
			previousShaders = shaderDigests(previous.Shaders)
			materialDiff.PreviousTargets = sortedShaderTargets(previousShaders)
		}
		if hasNext {
			nextShaders = shaderDigests(next.Shaders)
			materialDiff.NextTargets = sortedShaderTargets(nextShaders)
		}
		materialDiff.ChangedShaders = changedShaderDigests(previousShaders, nextShaders)

		switch {
		case !hadPrevious || !hasNext:
			materialDiff.Change = ChangeLayoutBreaking
			materialDiff.LayoutChanged = true
		case !reflect.DeepEqual(previous.Layout, next.Layout):
			materialDiff.Change = ChangeLayoutBreaking
			materialDiff.LayoutChanged = true
		case len(materialDiff.ChangedShaders) != 0:
			materialDiff.Change = ChangeShaderOnly
		}
		if materialDiff.Change != ChangeUnchanged {
			diff.Changed = true
		}
		diff.Materials = append(diff.Materials, materialDiff)
	}
	return diff
}

func materialMap(materials []Material) map[string]Material {
	out := make(map[string]Material, len(materials))
	for _, material := range materials {
		out[material.Name] = material
	}
	return out
}

func shaderDigests(shaders []Shader) map[result.Target]string {
	out := make(map[result.Target]string, len(shaders))
	for _, shader := range shaders {
		data, _ := json.Marshal(shader)
		sum := sha256.Sum256(data)
		out[shader.Target] = hex.EncodeToString(sum[:])
	}
	return out
}

func changedShaderDigests(previous, next map[result.Target]string) []ShaderDigest {
	targets := make(map[result.Target]struct{}, len(previous)+len(next))
	for target := range previous {
		targets[target] = struct{}{}
	}
	for target := range next {
		targets[target] = struct{}{}
	}
	ordered := make([]result.Target, 0, len(targets))
	for target := range targets {
		ordered = append(ordered, target)
	}
	sort.Slice(ordered, func(i, j int) bool { return ordered[i] < ordered[j] })

	out := make([]ShaderDigest, 0)
	for _, target := range ordered {
		previousDigest, hadPrevious := previous[target]
		nextDigest, hasNext := next[target]
		if hadPrevious && hasNext && previousDigest == nextDigest {
			continue
		}
		out = append(out, ShaderDigest{
			Target:         target,
			PreviousSHA256: previousDigest,
			NextSHA256:     nextDigest,
		})
	}
	return out
}

func sortedShaderTargets(shaders map[result.Target]string) []result.Target {
	out := make([]result.Target, 0, len(shaders))
	for target := range shaders {
		out = append(out, target)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func sortedTargets(targets []result.Target) []result.Target {
	set := targetSet(targets)
	out := make([]result.Target, 0, len(set))
	for target := range set {
		out = append(out, target)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func targetSet(targets []result.Target) map[result.Target]struct{} {
	set := make(map[result.Target]struct{}, len(targets))
	for _, target := range targets {
		set[target] = struct{}{}
	}
	return set
}

func targetDifference(left, right map[result.Target]struct{}) []result.Target {
	out := make([]result.Target, 0)
	for target := range left {
		if _, exists := right[target]; !exists {
			out = append(out, target)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}
