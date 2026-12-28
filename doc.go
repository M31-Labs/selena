// Package selena compiles materials for Kuda and GoSX. It emits WGSL, GLSL,
// Metal and GLSL ES from one material definition.
//
// Use m31labs.dev/selena/pipeline for .sel files that include compute blocks
// and for standalone .elio kernels. The adapter/kuda package links those
// stages into a resource plan and generates a Kuda package.
//
// The root Compile APIs parse a material with gotreesitter, lower it to IR,
// compute its binding descriptor and optionally emit shader source.
//
// The compile-result types (Target, CompileOptions, FragmentArtifact, Artifact
// and Result) are defined in package result, a leaf package that does not
// import the compiler. This package re-exports them as aliases, so a host that
// only reads or passes along compile output can import result and avoid
// linking the parser, the lowerer and the emitters.
package selena
