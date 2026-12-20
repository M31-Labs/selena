// Package mslcheck compiles emitted Metal Shading Language with Apple's
// offline compiler, `xcrun metal`, to prove the Metal emitter's output is
// valid. The check is optional: it reports Skipped on hosts without the
// Metal toolchain (Linux, or a Mac with only the Command Line Tools), so it
// gates wherever the toolchain exists and never fails elsewhere.
//
// xcrun finds the compiler through the active developer directory. A Mac
// whose xcode-select points at the Command Line Tools but that has
// Xcode.app installed still works: the check retries with
// DEVELOPER_DIR=/Applications/Xcode.app/Contents/Developer. Set DEVELOPER_DIR
// yourself to pick another Xcode.
package mslcheck

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// Result is the outcome of one compile.
type Result struct {
	// Skipped is true when no Metal compiler is installed.
	Skipped bool
	// Output is the compiler's combined output.
	Output string
}

// Toolchain describes the Metal compiler a check uses.
type Toolchain struct {
	// Path is the metal binary xcrun resolved.
	Path string
	// DeveloperDir is the DEVELOPER_DIR the check sets, or empty when the
	// active developer directory already has the compiler.
	DeveloperDir string
}

const xcodeDeveloperDir = "/Applications/Xcode.app/Contents/Developer"

var (
	findOnce  sync.Once
	toolchain Toolchain
	found     bool
)

// Find locates the Metal compiler. ok is false on hosts without one.
func Find() (Toolchain, bool) {
	findOnce.Do(func() { toolchain, found = find() })
	return toolchain, found
}

func find() (Toolchain, bool) {
	if runtime.GOOS != "darwin" {
		return Toolchain{}, false
	}
	if path, err := xcrunFind(""); err == nil {
		return Toolchain{Path: path}, true
	}
	if os.Getenv("DEVELOPER_DIR") != "" {
		return Toolchain{}, false
	}
	if _, err := os.Stat(xcodeDeveloperDir); err != nil {
		return Toolchain{}, false
	}
	if path, err := xcrunFind(xcodeDeveloperDir); err == nil {
		return Toolchain{Path: path, DeveloperDir: xcodeDeveloperDir}, true
	}
	return Toolchain{}, false
}

func xcrunFind(developerDir string) (string, error) {
	cmd := exec.Command("xcrun", "--sdk", "macosx", "--find", "metal")
	cmd.Env = environ(developerDir)
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	path := strings.TrimSpace(string(out))
	if path == "" {
		return "", errors.New("xcrun returned no metal path")
	}
	return path, nil
}

func environ(developerDir string) []string {
	env := os.Environ()
	if developerDir != "" {
		env = append(env, "DEVELOPER_DIR="+developerDir)
	}
	return env
}

// validateCapabilities recognizes the MSL capability syntax supported by the
// emitter and reports malformed uses before relying on a host Metal compiler.
func validateCapabilities(source string) error {
	code := maskComments(source)
	for _, token := range identifiers(code) {
		if strings.HasPrefix(token, "half") && len(token) > 4 {
			suffix := token[4:]
			if allDigits(suffix) && suffix != "2" && suffix != "3" && suffix != "4" {
				return fmt.Errorf("MSL capability validation: unsupported half vector type %q (expected half, half2, half3, or half4)", token)
			}
		}
	}
	for _, call := range []struct {
		name string
		args int
	}{
		{"simd_sum", 1},
		{"simd_shuffle", 2},
		{"simd_broadcast", 2},
	} {
		if err := validateCalls(code, call.name, call.args); err != nil {
			return err
		}
	}
	if err := validateTextureArrays(code); err != nil {
		return err
	}
	if err := validateIntersectors(code); err != nil {
		return err
	}
	return validateMeshAttributes(code)
}

func maskComments(source string) string {
	b := []byte(source)
	for i := 0; i+1 < len(b); {
		if b[i] == '/' && b[i+1] == '/' {
			for i < len(b) && b[i] != '\n' {
				b[i] = ' '
				i++
			}
			continue
		}
		if b[i] == '/' && b[i+1] == '*' {
			b[i], b[i+1] = ' ', ' '
			i += 2
			for i+1 < len(b) && !(b[i] == '*' && b[i+1] == '/') {
				if b[i] != '\n' {
					b[i] = ' '
				}
				i++
			}
			if i+1 < len(b) {
				b[i], b[i+1] = ' ', ' '
				i += 2
			}
			continue
		}
		i++
	}
	return string(b)
}

func identifiers(source string) []string {
	var out []string
	for i := 0; i < len(source); {
		if !isIdentStart(source[i]) {
			i++
			continue
		}
		start := i
		for i < len(source) && isIdent(source[i]) {
			i++
		}
		out = append(out, source[start:i])
	}
	return out
}

func isIdentStart(c byte) bool { return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }
func isIdent(c byte) bool      { return isIdentStart(c) || c >= '0' && c <= '9' }

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := range s {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func validateCalls(source, name string, wantArgs int) error {
	for i := 0; i < len(source); {
		rel := strings.Index(source[i:], name)
		if rel < 0 {
			return nil
		}
		i += rel
		endName := i + len(name)
		if i > 0 && isIdent(source[i-1]) || endName < len(source) && isIdent(source[endName]) {
			i = endName
			continue
		}
		open := endName
		for open < len(source) && (source[open] == ' ' || source[open] == '\t' || source[open] == '\n' || source[open] == '\r') {
			open++
		}
		if open == len(source) || source[open] != '(' {
			return fmt.Errorf("MSL capability validation: %s must be called with %d argument(s)", name, wantArgs)
		}
		count, close, ok := argumentCount(source, open)
		if !ok || count != wantArgs {
			return fmt.Errorf("MSL capability validation: %s requires %d argument(s)", name, wantArgs)
		}
		i = close + 1
	}
	return nil
}

func argumentCount(source string, open int) (int, int, bool) {
	depth, count, hasValue := 1, 0, false
	for i := open + 1; i < len(source); i++ {
		switch source[i] {
		case '(', '[', '{':
			depth++
			hasValue = true
		case ')':
			depth--
			if depth == 0 {
				if !hasValue && count == 0 {
					return 0, i, true
				}
				return count + 1, i, hasValue
			}
		case ']', '}':
			depth--
			if depth < 1 {
				return 0, i, false
			}
		case ',':
			if depth == 1 {
				if !hasValue {
					return 0, i, false
				}
				count++
				hasValue = false
				continue
			}
		}
		if depth == 1 && source[i] != ' ' && source[i] != '\t' && source[i] != '\n' && source[i] != '\r' {
			hasValue = true
		}
	}
	return 0, len(source), false
}

func genericBody(source string, open int) (string, int, bool) {
	depth := 0
	for i := open; i < len(source); i++ {
		switch source[i] {
		case '<':
			depth++
		case '>':
			depth--
			if depth == 0 {
				return source[open+1 : i], i, true
			}
		}
	}
	return "", len(source), false
}

func validateTextureArrays(source string) error {
	for i := 0; i < len(source); {
		rel := strings.Index(source[i:], "array")
		if rel < 0 {
			return nil
		}
		i += rel
		end := i + len("array")
		if i > 0 && isIdent(source[i-1]) || end < len(source) && isIdent(source[end]) {
			i = end
			continue
		}
		open := end
		for open < len(source) && (source[open] == ' ' || source[open] == '\t' || source[open] == '\n' || source[open] == '\r') {
			open++
		}
		if open == len(source) || source[open] != '<' {
			i = end
			continue
		}
		body, close, ok := genericBody(source, open)
		if strings.HasPrefix(strings.TrimSpace(body), "texture2d") || !ok && strings.Contains(source[open:], "texture2d") {
			if !ok {
				return fmt.Errorf("MSL capability validation: malformed array<texture2d<float>, N>; missing closing '>'")
			}
			parts := strings.Split(body, ",")
			if len(parts) != 2 || strings.TrimSpace(strings.ReplaceAll(strings.TrimSpace(parts[0]), " ", "")) != "texture2d<float>" || !positiveInteger(strings.TrimSpace(parts[1])) {
				return fmt.Errorf("MSL capability validation: expected array<texture2d<float>, N> with a positive integer N")
			}
		}
		i = close + 1
	}
	return nil
}

func positiveInteger(s string) bool {
	if !allDigits(s) {
		return false
	}
	return strings.TrimLeft(s, "0") != ""
}

func validateIntersectors(source string) error {
	const name = "raytracing::intersector"
	for i := 0; i < len(source); {
		rel := strings.Index(source[i:], name)
		if rel < 0 {
			return nil
		}
		i += rel
		open := i + len(name)
		for open < len(source) && (source[open] == ' ' || source[open] == '\t' || source[open] == '\n' || source[open] == '\r') {
			open++
		}
		if open == len(source) || source[open] != '<' {
			return fmt.Errorf("MSL capability validation: raytracing::intersector requires a triangle_data or bounding_box_data template argument")
		}
		arg, close, ok := genericBody(source, open)
		arg = strings.TrimSpace(arg)
		if !ok || arg != "triangle_data" && arg != "bounding_box_data" {
			return fmt.Errorf("MSL capability validation: raytracing::intersector requires triangle_data or bounding_box_data")
		}
		i = close + 1
	}
	return nil
}

func validateMeshAttributes(source string) error {
	for i := 0; i < len(source); {
		rel := strings.Index(source[i:], "[[")
		if rel < 0 {
			return nil
		}
		i += rel
		end := strings.Index(source[i+2:], "]]")
		if end < 0 {
			if strings.Contains(source[i:], "mesh") || strings.Contains(source[i:], "object") || strings.Contains(source[i:], "max_vertex_count") || strings.Contains(source[i:], "max_primitive_count") || strings.Contains(source[i:], "topology") {
				return fmt.Errorf("MSL capability validation: unterminated mesh stage attribute")
			}
			return nil
		}
		end += i + 2
		attr := strings.TrimSpace(source[i+2 : end])
		switch {
		case attr == "mesh" || attr == "object" || attr == "mesh_grid_properties":
		case strings.HasPrefix(attr, "mesh(") || strings.HasPrefix(attr, "object("):
			return fmt.Errorf("MSL capability validation: mesh and object stage attributes do not take arguments")
		case strings.HasPrefix(attr, "max_vertex_count"):
			if !validPositiveAttribute(attr, "max_vertex_count") {
				return fmt.Errorf("MSL capability validation: max_vertex_count requires a positive integer")
			}
		case strings.HasPrefix(attr, "max_primitive_count"):
			if !validPositiveAttribute(attr, "max_primitive_count") {
				return fmt.Errorf("MSL capability validation: max_primitive_count requires a positive integer")
			}
		case strings.HasPrefix(attr, "max_total_threads_per_threadgroup"):
			if !validPositiveAttribute(attr, "max_total_threads_per_threadgroup") {
				return fmt.Errorf("MSL capability validation: max_total_threads_per_threadgroup requires a positive integer")
			}
		case strings.HasPrefix(attr, "topology"):
			if !validTopologyAttribute(attr) {
				return fmt.Errorf("MSL capability validation: topology requires a supported string value")
			}
		}
		i = end + 2
	}
	return nil
}

func validPositiveAttribute(attr, name string) bool {
	if !strings.HasPrefix(attr, name) {
		return false
	}
	rest := strings.TrimSpace(strings.TrimPrefix(attr, name))
	if len(rest) < 3 || rest[0] != '(' || rest[len(rest)-1] != ')' {
		return false
	}
	return positiveInteger(strings.TrimSpace(rest[1 : len(rest)-1]))
}

func validTopologyAttribute(attr string) bool {
	if !strings.HasPrefix(attr, "topology") {
		return false
	}
	rest := strings.TrimSpace(strings.TrimPrefix(attr, "topology"))
	if len(rest) < 4 || rest[0] != '(' || rest[len(rest)-1] != ')' {
		return false
	}
	value := strings.TrimSpace(rest[1 : len(rest)-1])
	for _, allowed := range []string{`"point"`, `"line"`, `"triangle"`, `"line_strip"`, `"triangle_strip"`} {
		if value == allowed {
			return true
		}
	}
	return false
}

// Compile compiles one MSL source to an AIR object and discards it. A
// non-nil error means the compiler rejected the source; Output holds its
// diagnostics.
func Compile(source string) (Result, error) {
	if err := validateCapabilities(source); err != nil {
		return Result{Output: err.Error()}, err
	}
	tc, ok := Find()
	if !ok {
		return Result{Skipped: true}, nil
	}
	dir, err := os.MkdirTemp("", "selena-msl-*")
	if err != nil {
		return Result{}, err
	}
	defer os.RemoveAll(dir)
	src := filepath.Join(dir, "shader.metal")
	if err := os.WriteFile(src, []byte(source), 0o644); err != nil {
		return Result{}, err
	}
	cmd := exec.Command("xcrun", "--sdk", "macosx", "metal", "-c", src, "-o", filepath.Join(dir, "shader.air"))
	cmd.Dir = dir
	cmd.Env = environ(tc.DeveloperDir)
	out, err := cmd.CombinedOutput()
	res := Result{Output: string(out)}
	if err != nil {
		return res, fmt.Errorf("xcrun metal: %w\n%s", err, out)
	}
	return res, nil
}
