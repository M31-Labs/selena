package pipeline

import (
	"bytes"
	"fmt"

	"m31labs.dev/selena/compute"
	computeir "m31labs.dev/selena/compute/ir"
	computeparse "m31labs.dev/selena/compute/parse"
)

// Split separates top-level compute { ... } blocks from Selena declarations.
// All blocks share one compute module. The two sources retain byte offsets,
// tabs and line endings so both parsers can report positions in the same file.
// A missing side is nil. Neither returned slice aliases src.
func Split(src []byte) (material, kernels []byte, err error) {
	material, kernels, _, err = SplitWithBlocks(src)
	return material, kernels, err
}

// ComputeBlock records the byte offsets of a compute block, from the first
// byte of the compute keyword to just past the closing brace.
type ComputeBlock struct{ Start, End int }

// SplitWithBlocks also reports the regions that use compute syntax. Editors
// need these even on blank lines inside a block.
func SplitWithBlocks(src []byte) (material, kernels []byte, blocks []ComputeBlock, err error) {
	material = bytes.Clone(src)
	declStart, hasMaterial := true, false
	depth, open := 0, 0
	marker, body := -1, -1
	for i := 0; i < len(src); {
		c := src[i]
		switch {
		case isSpace(c):
			i++
			continue
		case bytes.HasPrefix(src[i:], []byte("//")):
			i += 2
			for i < len(src) && src[i] != '\n' && src[i] != '\r' {
				i++
			}
			continue
		case bytes.HasPrefix(src[i:], []byte("/*")):
			start := i
			i += 2
			level, nested := 1, false
			for i < len(src) && level > 0 {
				switch {
				case bytes.HasPrefix(src[i:], []byte("/*")):
					level++
					nested = true
					i += 2
				case bytes.HasPrefix(src[i:], []byte("*/")):
					level--
					i += 2
				default:
					i++
				}
			}
			if level != 0 {
				return nil, nil, nil, sourceError(src, start, "unterminated block comment")
			}
			if nested {
				// Both grammars recognize ordinary block comments but stop at
				// the first closer, so mask a nested comment as one unit.
				mask(material[start:i])
			}
			continue
		}

		// Only the first token of a declaration can introduce compute.
		// For example, "material compute {" names a regular material.
		if declStart && bytes.HasPrefix(src[i:], []byte("compute")) {
			end := i + len("compute")
			if end == len(src) || !isIdentByte(src[end]) {
				marker, i, declStart = i, end, false
				continue
			}
		}
		if marker >= 0 && body < 0 && c != '{' {
			return nil, nil, nil, sourceError(src, i, "expected '{' after compute")
		}
		if marker < 0 {
			hasMaterial = true
		}
		declStart = false
		switch c {
		case '{':
			if depth == 0 {
				open = i
				if marker >= 0 {
					body = i + 1
				}
			}
			depth++
		case '}':
			if depth == 0 {
				return nil, nil, nil, sourceError(src, i, "unexpected '}'")
			}
			depth--
			if depth == 0 {
				declStart = true
				if marker >= 0 {
					if kernels == nil {
						kernels = bytes.Clone(src)
						mask(kernels)
					}
					blocks = append(blocks, ComputeBlock{Start: marker, End: i + 1})
					copy(kernels[body:i], material[body:i])
					mask(material[marker : i+1])
					marker, body = -1, -1
				}
			}
		}
		i++
	}
	if marker >= 0 && body < 0 {
		return nil, nil, nil, sourceError(src, marker, "expected '{' after compute")
	}
	if depth != 0 {
		return nil, nil, nil, sourceError(src, open, "unclosed '{'")
	}
	if !hasMaterial {
		material = nil
	}
	return material, kernels, blocks, nil
}

func sourceError(src []byte, offset int, message string) error {
	line := 1 + bytes.Count(src[:offset], []byte{'\n'})
	col := offset - bytes.LastIndexByte(src[:offset], '\n')
	return fmt.Errorf("%d:%d: %s", line, col, message)
}

func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v'
}

func isIdentByte(c byte) bool {
	return c == '_' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9'
}

func mask(b []byte) {
	for i, c := range b {
		if !isSpace(c) {
			b[i] = ' '
		}
	}
}

// ParseCompute parses and checks the kernel source returned by Split. It also
// accepts an existing standalone compute source without a compute wrapper.
func ParseCompute(src []byte) (*computeir.Module, error) {
	module, err := computeparse.Parse(string(src))
	if err != nil {
		return nil, err
	}
	if err := compute.Check(module); err != nil {
		return nil, err
	}
	return module, nil
}
