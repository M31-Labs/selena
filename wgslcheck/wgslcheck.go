// Package wgslcheck is a token-level lint for WGSL source. It needs no
// external binary. It is not a full validator: it does not parse the grammar
// or check types, so run naga or a browser compiler for that. It reports:
//
//   - Lexical errors (unterminated nested block comments) and unbalanced delimiters
//   - WGSL keywords and the reserved words of W3C WGSL section 15.3 used as
//     identifiers (for example `active`, `filter`, `target`, `ref`, `self`)
//   - Duplicate top-level declarations and duplicate @group/@binding pairs
//   - WebGPU baseline resource limits: storage buffers (<= 8), uniform buffers
//     (<= 12), sampled textures (<= 16), storage textures (<= 4), samplers
//     (<= 16), compute workgroup shared memory (<= 16384 B), and
//     @workgroup_size invocations (<= 256)
//   - Stage-invalid constructs (missing @workgroup_size on @compute, implicit
//     derivatives or textureSample in @compute or @vertex, workgroupBarrier in
//     @vertex or @fragment) and warnings for implicit-LOD sampling and
//     derivatives under non-uniform control flow
//
// Resource limits and @group/@binding uniqueness apply per entry point. When a
// module has more than one entry point, each module-scope resource is
// attributed to the entry points that use it, directly or through the
// functions they call, matching identifiers by name. A local variable that
// shadows a module-scope name counts as a use, so the count can be too high but
// not too low. A module with zero or one entry point is checked as a whole.
package wgslcheck

import (
	"fmt"
	"strconv"
	"strings"
)

// Severity classifies a static validation diagnostic.
type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
)

// Diagnostic is one finding anchored to a 1-based line and column in the WGSL source.
type Diagnostic struct {
	Code     string   `json:"code"`
	Severity Severity `json:"severity"`
	Line     int      `json:"line"`
	Column   int      `json:"column"`
	Message  string   `json:"message"`
}

func (d Diagnostic) String() string {
	return fmt.Sprintf("%d:%d: %s [%s]: %s", d.Line, d.Column, d.Severity, d.Code, d.Message)
}

// Limits configures the WebGPU resource ceilings checked by ValidateWithLimits.
// Zero values fall back to DefaultLimits().
type Limits struct {
	MaxStorageBuffersPerStage         int
	MaxUniformBuffersPerStage         int
	MaxSampledTexturesPerStage        int
	MaxSamplersPerStage               int
	MaxStorageTexturesPerStage        int
	MaxComputeWorkgroupStorageBytes   int
	MaxComputeInvocationsPerWorkgroup int
	MaxComputeWorkgroupSizeX          int
	MaxComputeWorkgroupSizeY          int
	MaxComputeWorkgroupSizeZ          int
}

// DefaultLimits returns the W3C WebGPU baseline minimum limits that hold across
// every conformant browser and GPU adapter.
func DefaultLimits() Limits {
	return Limits{
		MaxStorageBuffersPerStage:         8,
		MaxUniformBuffersPerStage:         12,
		MaxSampledTexturesPerStage:        16,
		MaxSamplersPerStage:               16,
		MaxStorageTexturesPerStage:        4,
		MaxComputeWorkgroupStorageBytes:   16384,
		MaxComputeInvocationsPerWorkgroup: 256,
		MaxComputeWorkgroupSizeX:          256,
		MaxComputeWorkgroupSizeY:          256,
		MaxComputeWorkgroupSizeZ:          64,
	}
}

func (l Limits) resolved() Limits {
	def := DefaultLimits()
	if l.MaxStorageBuffersPerStage <= 0 {
		l.MaxStorageBuffersPerStage = def.MaxStorageBuffersPerStage
	}
	if l.MaxUniformBuffersPerStage <= 0 {
		l.MaxUniformBuffersPerStage = def.MaxUniformBuffersPerStage
	}
	if l.MaxSampledTexturesPerStage <= 0 {
		l.MaxSampledTexturesPerStage = def.MaxSampledTexturesPerStage
	}
	if l.MaxStorageTexturesPerStage <= 0 {
		l.MaxStorageTexturesPerStage = def.MaxStorageTexturesPerStage
	}
	if l.MaxSamplersPerStage <= 0 {
		l.MaxSamplersPerStage = def.MaxSamplersPerStage
	}
	if l.MaxComputeWorkgroupStorageBytes <= 0 {
		l.MaxComputeWorkgroupStorageBytes = def.MaxComputeWorkgroupStorageBytes
	}
	if l.MaxComputeInvocationsPerWorkgroup <= 0 {
		l.MaxComputeInvocationsPerWorkgroup = def.MaxComputeInvocationsPerWorkgroup
	}
	if l.MaxComputeWorkgroupSizeX <= 0 {
		l.MaxComputeWorkgroupSizeX = def.MaxComputeWorkgroupSizeX
	}
	if l.MaxComputeWorkgroupSizeY <= 0 {
		l.MaxComputeWorkgroupSizeY = def.MaxComputeWorkgroupSizeY
	}
	if l.MaxComputeWorkgroupSizeZ <= 0 {
		l.MaxComputeWorkgroupSizeZ = def.MaxComputeWorkgroupSizeZ
	}
	return l
}

// Stats summarizes the resource usage and entry points found in a WGSL module.
type Stats struct {
	StorageBuffers       int      `json:"storageBuffers"`
	UniformBuffers       int      `json:"uniformBuffers"`
	SampledTextures      int      `json:"sampledTextures"`
	Samplers             int      `json:"samplers"`
	StorageTextures      int      `json:"storageTextures"`
	WorkgroupMemoryBytes int      `json:"workgroupMemoryBytes"`
	EntryPoints          []string `json:"entryPoints,omitempty"`
}

// Result holds all diagnostics and extracted resource statistics for a module.
type Result struct {
	Diagnostics []Diagnostic `json:"diagnostics,omitempty"`
	Stats       Stats        `json:"stats"`
}

// OK reports whether validation found zero errors (warnings are allowed).
func (r Result) OK() bool {
	for _, d := range r.Diagnostics {
		if d.Severity == SeverityError {
			return false
		}
	}
	return true
}

// Errors returns only the error-severity diagnostics.
func (r Result) Errors() []Diagnostic {
	var out []Diagnostic
	for _, d := range r.Diagnostics {
		if d.Severity == SeverityError {
			out = append(out, d)
		}
	}
	return out
}

// Warnings returns only the warning-severity diagnostics.
func (r Result) Warnings() []Diagnostic {
	var out []Diagnostic
	for _, d := range r.Diagnostics {
		if d.Severity == SeverityWarning {
			out = append(out, d)
		}
	}
	return out
}

// Err returns a combined error if any error-severity diagnostic was recorded, or nil.
func (r Result) Err() error {
	errs := r.Errors()
	if len(errs) == 0 {
		return nil
	}
	var b strings.Builder
	for i, d := range errs {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(d.String())
	}
	return fmt.Errorf("%s", b.String())
}

// Validate checks a WGSL module against W3C WGSL syntax hygiene and default
// WebGPU baseline limits.
func Validate(source string) Result {
	return ValidateWithLimits(source, DefaultLimits())
}

// ValidateWithLimits checks a WGSL module against custom WebGPU resource limits.
func ValidateWithLimits(source string, limits Limits) Result {
	lim := limits.resolved()
	c := &checker{
		limits:      lim,
		topDecls:    map[string]token{},
		constValues: map[string]int{},
		funcs:       map[string]*funcInfo{},
	}
	toks, lexDiags := tokenize(source)
	c.res.Diagnostics = append(c.res.Diagnostics, lexDiags...)
	c.toks = toks
	c.checkDelimiters()
	c.scanModule()
	c.checkBudgets()
	return c.res
}

type tokKind int

const (
	tokEOF tokKind = iota
	tokIdent
	tokNumber
	tokPunct
)

type token struct {
	kind tokKind
	text string
	line int
	col  int
}

func tokenize(src string) ([]token, []Diagnostic) {
	var toks []token
	var diags []Diagnostic
	n := len(src)
	line, col := 1, 1
	i := 0
	for i < n {
		ch := src[i]
		// Whitespace
		if ch == ' ' || ch == '\t' || ch == '\r' {
			i++
			col++
			continue
		}
		if ch == '\n' {
			i++
			line++
			col = 1
			continue
		}
		// Line comment
		if ch == '/' && i+1 < n && src[i+1] == '/' {
			i += 2
			col += 2
			for i < n && src[i] != '\n' {
				i++
				col++
			}
			continue
		}
		// Nested block comment (WGSL supports nested /* /* */ */)
		if ch == '/' && i+1 < n && src[i+1] == '*' {
			startLine, startCol := line, col
			depth := 1
			i += 2
			col += 2
			for i < n && depth > 0 {
				if src[i] == '/' && i+1 < n && src[i+1] == '*' {
					depth++
					i += 2
					col += 2
					continue
				}
				if src[i] == '*' && i+1 < n && src[i+1] == '/' {
					depth--
					i += 2
					col += 2
					continue
				}
				if src[i] == '\n' {
					line++
					col = 1
				} else {
					col++
				}
				i++
			}
			if depth > 0 {
				diags = append(diags, Diagnostic{
					Code:     "WGSL0001",
					Severity: SeverityError,
					Line:     startLine,
					Column:   startCol,
					Message:  "unterminated block comment",
				})
			}
			continue
		}
		// Identifier
		if isIdentStart(ch) {
			start := i
			startCol := col
			i++
			col++
			for i < n && isIdentPart(src[i]) {
				i++
				col++
			}
			toks = append(toks, token{kind: tokIdent, text: src[start:i], line: line, col: startCol})
			continue
		}
		// Number literal (hex, float, int with optional f/h/u/i suffix)
		if (ch >= '0' && ch <= '9') || (ch == '.' && i+1 < n && src[i+1] >= '0' && src[i+1] <= '9') {
			start := i
			startCol := col
			if ch == '0' && i+1 < n && (src[i+1] == 'x' || src[i+1] == 'X') {
				i += 2
				col += 2
				for i < n && (isHexDigit(src[i]) || src[i] == '.' || src[i] == 'p' || src[i] == 'P') {
					if (src[i] == 'p' || src[i] == 'P') && i+1 < n && (src[i+1] == '+' || src[i+1] == '-') {
						i += 2
						col += 2
						continue
					}
					i++
					col++
				}
			} else {
				for i < n && ((src[i] >= '0' && src[i] <= '9') || src[i] == '.') {
					i++
					col++
				}
				if i < n && (src[i] == 'e' || src[i] == 'E') {
					i++
					col++
					if i < n && (src[i] == '+' || src[i] == '-') {
						i++
						col++
					}
					for i < n && src[i] >= '0' && src[i] <= '9' {
						i++
						col++
					}
				}
			}
			if i < n && (src[i] == 'f' || src[i] == 'h' || src[i] == 'u' || src[i] == 'i') {
				i++
				col++
			}
			toks = append(toks, token{kind: tokNumber, text: src[start:i], line: line, col: startCol})
			continue
		}
		// Two-char punctuation tokens that matter for syntax
		if i+1 < n {
			two := src[i : i+2]
			switch two {
			case "->", "==", "!=", "<=", ">=", "&&", "||", "+=", "-=", "*=", "/=", "%=", "&=", "|=", "^=", "<<", ">>":
				toks = append(toks, token{kind: tokPunct, text: two, line: line, col: col})
				i += 2
				col += 2
				continue
			}
		}
		toks = append(toks, token{kind: tokPunct, text: src[i : i+1], line: line, col: col})
		i++
		col++
	}
	return toks, diags
}

func isIdentStart(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_'
}

func isIdentPart(c byte) bool {
	return isIdentStart(c) || (c >= '0' && c <= '9')
}

func isHexDigit(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

type bindingCoord struct {
	group   int
	binding int
}

type checker struct {
	toks        []token
	limits      Limits
	res         Result
	topDecls    map[string]token
	constValues map[string]int
	// resources lists every module-scope var in source order.
	resources []resource
	// funcs maps a function name to the identifiers its body mentions.
	funcs map[string]*funcInfo
	// entries lists the entry points in source order.
	entries []entryPoint
}

type resKind int

const (
	resStorage resKind = iota
	resUniform
	resWorkgroup
	resTexture
	resStorageTexture
	resSampler
	resOther
)

type resource struct {
	name     string
	kind     resKind
	bytes    int
	hasCoord bool
	coord    bindingCoord
	tok      token // @group/@binding attribute, for diagnostics
}

type funcInfo struct {
	idents map[string]bool
}

type entryPoint struct {
	name string
	tok  token
}

// closeAngle returns how many open '<' a punctuation token closes. The
// tokenizer merges '>>' and '>=' into one token, so a nested type such as
// array<vec4<f32>> ends in one '>>' token.
func closeAngle(text string) int {
	switch text {
	case ">", ">=":
		return 1
	case ">>":
		return 2
	}
	return 0
}

func (c *checker) addErr(code string, tok token, format string, args ...any) {
	c.res.Diagnostics = append(c.res.Diagnostics, Diagnostic{
		Code:     code,
		Severity: SeverityError,
		Line:     tok.line,
		Column:   tok.col,
		Message:  fmt.Sprintf(format, args...),
	})
}

func (c *checker) addWarn(code string, tok token, format string, args ...any) {
	c.res.Diagnostics = append(c.res.Diagnostics, Diagnostic{
		Code:     code,
		Severity: SeverityWarning,
		Line:     tok.line,
		Column:   tok.col,
		Message:  fmt.Sprintf(format, args...),
	})
}

func (c *checker) checkDelimiters() {
	type frame struct {
		tok  token
		want string
	}
	var stack []frame
	for _, t := range c.toks {
		if t.kind != tokPunct {
			continue
		}
		switch t.text {
		case "{":
			stack = append(stack, frame{tok: t, want: "}"})
		case "(":
			stack = append(stack, frame{tok: t, want: ")"})
		case "[":
			stack = append(stack, frame{tok: t, want: "]"})
		case "}", ")", "]":
			if len(stack) == 0 {
				c.addErr("WGSL0002", t, "unexpected closing delimiter %q", t.text)
				continue
			}
			top := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if top.want != t.text {
				c.addErr("WGSL0002", t, "mismatched delimiter %q (expected %q to close %q from %d:%d)",
					t.text, top.want, top.tok.text, top.tok.line, top.tok.col)
			}
		}
	}
	for _, rem := range stack {
		c.addErr("WGSL0002", rem.tok, "unclosed delimiter %q", rem.tok.text)
	}
}

type parsedAttr struct {
	name string
	tok  token
	args []token
}

func (c *checker) parseAttrs(i int) ([]parsedAttr, int) {
	var attrs []parsedAttr
	n := len(c.toks)
	for i < n && c.toks[i].kind == tokPunct && c.toks[i].text == "@" {
		if i+1 >= n || c.toks[i+1].kind != tokIdent {
			c.addErr("WGSL0003", c.toks[i], "expected attribute name after '@'")
			i++
			continue
		}
		a := parsedAttr{name: c.toks[i+1].text, tok: c.toks[i+1]}
		i += 2
		if i < n && c.toks[i].kind == tokPunct && c.toks[i].text == "(" {
			i++
			depth := 1
			for i < n && depth > 0 {
				if c.toks[i].kind == tokPunct && c.toks[i].text == "(" {
					depth++
				} else if c.toks[i].kind == tokPunct && c.toks[i].text == ")" {
					depth--
					if depth == 0 {
						i++
						break
					}
				}
				a.args = append(a.args, c.toks[i])
				i++
			}
		}
		attrs = append(attrs, a)
	}
	return attrs, i
}

func (c *checker) scanModule() {
	n := len(c.toks)
	i := 0
	for i < n {
		attrs, next := c.parseAttrs(i)
		i = next
		if i >= n {
			break
		}
		t := c.toks[i]
		if t.kind != tokIdent {
			i++
			continue
		}
		switch t.text {
		case "enable", "requires", "diagnostic":
			i = c.skipToSemi(i)
		case "alias":
			i = c.parseAlias(i)
		case "struct":
			i = c.parseStruct(i)
		case "const", "override":
			i = c.parseModuleConst(i)
		case "var":
			i = c.parseModuleVar(attrs, i)
		case "fn":
			i = c.parseFunction(attrs, i)
		default:
			i++
		}
	}
}

func (c *checker) skipToSemi(i int) int {
	n := len(c.toks)
	for i < n {
		if c.toks[i].kind == tokPunct && c.toks[i].text == ";" {
			return i + 1
		}
		i++
	}
	return n
}

func (c *checker) checkDeclName(kind string, tok token) {
	if tok.kind != tokIdent {
		return
	}
	if reason, bad := wgslForbiddenIdent(tok.text); bad {
		c.addErr("WGSL1001", tok, "%s name %q is %s in WGSL", kind, tok.text, reason)
	}
}

func (c *checker) recordTopDecl(kind string, tok token) {
	if tok.kind != tokIdent {
		return
	}
	if prev, exists := c.topDecls[tok.text]; exists {
		c.addErr("WGSL1002", tok, "duplicate %s %q (previously declared at %d:%d)", kind, tok.text, prev.line, prev.col)
		return
	}
	c.topDecls[tok.text] = tok
}

func (c *checker) parseAlias(i int) int {
	n := len(c.toks)
	i++ // skip 'alias'
	if i < n && c.toks[i].kind == tokIdent {
		c.checkDeclName("alias", c.toks[i])
		c.recordTopDecl("alias", c.toks[i])
		i++
	}
	return c.skipToSemi(i)
}

func (c *checker) parseStruct(i int) int {
	n := len(c.toks)
	i++ // skip 'struct'
	if i < n && c.toks[i].kind == tokIdent {
		c.checkDeclName("struct", c.toks[i])
		c.recordTopDecl("struct", c.toks[i])
		i++
	}
	for i < n && !(c.toks[i].kind == tokPunct && c.toks[i].text == "{") {
		i++
	}
	if i >= n {
		return n
	}
	i++ // enter '{'
	fields := map[string]token{}
	for i < n {
		if c.toks[i].kind == tokPunct && c.toks[i].text == "}" {
			i++
			if i < n && c.toks[i].kind == tokPunct && c.toks[i].text == ";" {
				i++
			}
			return i
		}
		_, i = c.parseAttrs(i)
		if i >= n || (c.toks[i].kind == tokPunct && c.toks[i].text == "}") {
			continue
		}
		if c.toks[i].kind == tokIdent {
			ftok := c.toks[i]
			c.checkDeclName("struct field", ftok)
			if prev, dup := fields[ftok.text]; dup {
				c.addErr("WGSL1002", ftok, "duplicate struct field %q (previously declared at %d:%d)", ftok.text, prev.line, prev.col)
			} else {
				fields[ftok.text] = ftok
			}
			i++
		}
		// Skip field type up to ',' or '}'
		angleDepth := 0
		for i < n {
			tx := c.toks[i].text
			if c.toks[i].kind == tokPunct {
				if tx == "<" {
					angleDepth++
				} else if k := closeAngle(tx); k > 0 && angleDepth > 0 {
					angleDepth = max(angleDepth-k, 0)
				} else if tx == "," && angleDepth == 0 {
					i++
					break
				} else if tx == "}" && angleDepth == 0 {
					break
				}
			}
			i++
		}
	}
	return n
}

func (c *checker) parseModuleConst(i int) int {
	n := len(c.toks)
	kind := c.toks[i].text
	i++
	if i >= n || c.toks[i].kind != tokIdent {
		return c.skipToSemi(i)
	}
	nameTok := c.toks[i]
	c.checkDeclName(kind, nameTok)
	c.recordTopDecl(kind, nameTok)
	i++
	// Record simple integer constants so array<f32, CONST_N> workgroup sizes work.
	for i < n && !(c.toks[i].kind == tokPunct && (c.toks[i].text == "=" || c.toks[i].text == ";")) {
		i++
	}
	if i < n && c.toks[i].kind == tokPunct && c.toks[i].text == "=" {
		i++
		valStart := i
		valEnd := i
		for valEnd < n && !(c.toks[valEnd].kind == tokPunct && c.toks[valEnd].text == ";") {
			valEnd++
		}
		if v, ok := c.evalIntExpr(c.toks[valStart:valEnd]); ok {
			c.constValues[nameTok.text] = v
		}
		if valEnd < n {
			return valEnd + 1
		}
		return n
	}
	return c.skipToSemi(i)
}

func (c *checker) parseModuleVar(attrs []parsedAttr, i int) int {
	n := len(c.toks)
	varTok := c.toks[i]
	i++ // skip 'var'

	addrSpace := ""
	if i < n && c.toks[i].kind == tokPunct && c.toks[i].text == "<" {
		i++
		if i < n && c.toks[i].kind == tokIdent {
			addrSpace = c.toks[i].text
		}
		depth := 1
		for i < n && depth > 0 {
			if c.toks[i].kind == tokPunct && c.toks[i].text == "<" {
				depth++
			} else if c.toks[i].kind == tokPunct && closeAngle(c.toks[i].text) > 0 {
				depth -= closeAngle(c.toks[i].text)
			}
			i++
		}
	}

	var nameTok token
	if i < n && c.toks[i].kind == tokIdent {
		nameTok = c.toks[i]
		c.checkDeclName("var", nameTok)
		c.recordTopDecl("var", nameTok)
		i++
	}

	// Collect type tokens after ':' until '=' or ';'.
	var typeToks []token
	if i < n && c.toks[i].kind == tokPunct && c.toks[i].text == ":" {
		i++
		for i < n && !(c.toks[i].kind == tokPunct && (c.toks[i].text == "=" || c.toks[i].text == ";")) {
			typeToks = append(typeToks, c.toks[i])
			i++
		}
	}
	end := c.skipToSemi(i)

	// Check @group / @binding uniqueness.
	hasGroup, hasBinding := false, false
	groupVal, bindingVal := 0, 0
	var bindTok token
	for _, a := range attrs {
		switch a.name {
		case "group":
			if v, ok := c.evalIntExpr(a.args); ok {
				hasGroup = true
				groupVal = v
				bindTok = a.tok
			}
		case "binding":
			if v, ok := c.evalIntExpr(a.args); ok {
				hasBinding = true
				bindingVal = v
				bindTok = a.tok
			}
		}
	}
	res := resource{tok: bindTok}
	if hasGroup && hasBinding {
		res.hasCoord = true
		res.coord = bindingCoord{group: groupVal, binding: bindingVal}
	}
	if nameTok.text != "" {
		res.name = nameTok.text
	}
	res.kind = resOther
	switch addrSpace {
	case "storage":
		res.kind = resStorage
		c.res.Stats.StorageBuffers++
	case "uniform":
		res.kind = resUniform
		c.res.Stats.UniformBuffers++
	case "workgroup":
		res.kind = resWorkgroup
		res.bytes = c.typeByteSize(typeToks)
		c.res.Stats.WorkgroupMemoryBytes += res.bytes
	case "":
		if len(typeToks) > 0 && typeToks[0].kind == tokIdent {
			tname := typeToks[0].text
			switch {
			case strings.HasPrefix(tname, "texture_storage_"):
				res.kind = resStorageTexture
				c.res.Stats.StorageTextures++
			case strings.HasPrefix(tname, "texture_"):
				res.kind = resTexture
				c.res.Stats.SampledTextures++
			case tname == "sampler" || tname == "sampler_comparison":
				res.kind = resSampler
				c.res.Stats.Samplers++
			}
		}
	}
	c.resources = append(c.resources, res)
	_ = varTok
	return end
}

func (c *checker) parseFunction(attrs []parsedAttr, i int) int {
	n := len(c.toks)
	fnTok := c.toks[i]
	i++ // skip 'fn'
	fnName := ""
	if i < n && c.toks[i].kind == tokIdent {
		c.checkDeclName("function", c.toks[i])
		c.recordTopDecl("function", c.toks[i])
		fnName = c.toks[i].text
		i++
	}

	stage := ""
	hasWGSize := false
	for _, a := range attrs {
		switch a.name {
		case "compute":
			stage = "compute"
		case "vertex":
			stage = "vertex"
		case "fragment":
			stage = "fragment"
		case "workgroup_size":
			hasWGSize = true
			c.checkWorkgroupSize(a)
		}
	}
	if stage != "" && fnName != "" {
		c.res.Stats.EntryPoints = append(c.res.Stats.EntryPoints, fnName)
		c.entries = append(c.entries, entryPoint{name: fnName, tok: fnTok})
	}
	if stage == "compute" && !hasWGSize {
		c.addErr("WGSL3001", fnTok, "@compute entry point %q is missing @workgroup_size(...)", fnName)
	}

	// Check parameter names inside (...).
	if i < n && c.toks[i].kind == tokPunct && c.toks[i].text == "(" {
		i++
		paramNames := map[string]token{}
		for i < n && !(c.toks[i].kind == tokPunct && c.toks[i].text == ")") {
			_, i = c.parseAttrs(i)
			if i >= n || (c.toks[i].kind == tokPunct && c.toks[i].text == ")") {
				break
			}
			if c.toks[i].kind == tokIdent {
				ptok := c.toks[i]
				c.checkDeclName("parameter", ptok)
				if prev, dup := paramNames[ptok.text]; dup {
					c.addErr("WGSL1002", ptok, "duplicate parameter %q in %s (previous at %d:%d)", ptok.text, fnName, prev.line, prev.col)
				} else {
					paramNames[ptok.text] = ptok
				}
				i++
			}
			// Skip parameter type until ',' or ')'
			angleDepth := 0
			parenDepth := 0
			for i < n {
				tx := c.toks[i].text
				if c.toks[i].kind == tokPunct {
					switch tx {
					case "<":
						angleDepth++
					case ">", ">>", ">=":
						angleDepth = max(angleDepth-closeAngle(tx), 0)
					case "(":
						parenDepth++
					case ")":
						if parenDepth == 0 && angleDepth == 0 {
							goto endParam
						}
						parenDepth--
					case ",":
						if parenDepth == 0 && angleDepth == 0 {
							i++
							goto endParam
						}
					}
				}
				i++
			}
		endParam:
		}
		if i < n && c.toks[i].kind == tokPunct && c.toks[i].text == ")" {
			i++
		}
	}

	// Skip return type attributes / type until '{'.
	for i < n && !(c.toks[i].kind == tokPunct && c.toks[i].text == "{") {
		i++
	}
	if i >= n {
		return n
	}

	start := i
	end := c.scanFunctionBody(stage, fnName, i)
	if fnName != "" {
		info := &funcInfo{idents: map[string]bool{}}
		for _, t := range c.toks[start:min(end, n)] {
			if t.kind == tokIdent {
				info.idents[t.text] = true
			}
		}
		c.funcs[fnName] = info
	}
	return end
}

func (c *checker) checkWorkgroupSize(a parsedAttr) {
	// Split args on top-level commas.
	var dims []int
	var cur []token
	for _, t := range a.args {
		if t.kind == tokPunct && t.text == "," {
			if v, ok := c.evalIntExpr(cur); ok {
				dims = append(dims, v)
			}
			cur = nil
			continue
		}
		cur = append(cur, t)
	}
	if len(cur) > 0 {
		if v, ok := c.evalIntExpr(cur); ok {
			dims = append(dims, v)
		}
	}
	if len(dims) == 0 || len(dims) > 3 {
		return
	}
	x, y, z := dims[0], 1, 1
	if len(dims) >= 2 {
		y = dims[1]
	}
	if len(dims) == 3 {
		z = dims[2]
	}
	if x <= 0 || y <= 0 || z <= 0 {
		c.addErr("WGSL2006", a.tok, "@workgroup_size dimensions must be positive, got (%d, %d, %d)", x, y, z)
		return
	}
	if x > c.limits.MaxComputeWorkgroupSizeX || y > c.limits.MaxComputeWorkgroupSizeY || z > c.limits.MaxComputeWorkgroupSizeZ {
		c.addErr("WGSL2006", a.tok, "@workgroup_size(%d, %d, %d) exceeds baseline axis limits (%d, %d, %d)",
			x, y, z, c.limits.MaxComputeWorkgroupSizeX, c.limits.MaxComputeWorkgroupSizeY, c.limits.MaxComputeWorkgroupSizeZ)
	}
	if x*y*z > c.limits.MaxComputeInvocationsPerWorkgroup {
		c.addErr("WGSL2006", a.tok, "@workgroup_size(%d, %d, %d) = %d invocations exceeds WebGPU baseline limit %d",
			x, y, z, x*y*z, c.limits.MaxComputeInvocationsPerWorkgroup)
	}
}

func (c *checker) scanFunctionBody(stage, fnName string, i int) int {
	n := len(c.toks)
	i++ // skip opening '{'
	braceDepth := 1
	// Track depths of control-flow blocks (if/else/for/while/loop/switch) to
	// flag implicit-LOD textureSample / derivatives inside conditional control flow.
	var branchBraceDepths []int
	pendingBranch := false

	for i < n && braceDepth > 0 {
		t := c.toks[i]
		if t.kind == tokPunct {
			switch t.text {
			case "{":
				braceDepth++
				if pendingBranch {
					branchBraceDepths = append(branchBraceDepths, braceDepth)
					pendingBranch = false
				}
			case "}":
				if len(branchBraceDepths) > 0 && branchBraceDepths[len(branchBraceDepths)-1] == braceDepth {
					branchBraceDepths = branchBraceDepths[:len(branchBraceDepths)-1]
				}
				braceDepth--
			}
			i++
			continue
		}
		if t.kind == tokIdent {
			switch t.text {
			case "if", "else", "for", "while", "loop", "switch":
				pendingBranch = true
			case "let", "var", "const":
				j := i + 1
				// Skip optional <addrSpace> on local var<function>
				if t.text == "var" && j < n && c.toks[j].kind == tokPunct && c.toks[j].text == "<" {
					depth := 1
					j++
					for j < n && depth > 0 {
						if c.toks[j].kind == tokPunct && c.toks[j].text == "<" {
							depth++
						} else if c.toks[j].kind == tokPunct && c.toks[j].text == ">" {
							depth--
						}
						j++
					}
				}
				if j < n && c.toks[j].kind == tokIdent {
					c.checkDeclName("local "+t.text, c.toks[j])
				}
			case "textureSample", "textureSampleBias", "textureSampleCompare",
				"dpdx", "dpdy", "fwidth", "dpdxCoarse", "dpdxFine", "dpdyCoarse", "dpdyFine", "fwidthCoarse", "fwidthFine":
				if i+1 < n && c.toks[i+1].kind == tokPunct && c.toks[i+1].text == "(" {
					if stage == "compute" || stage == "vertex" {
						c.addErr("WGSL3002", t, "%s() is only valid in fragment shaders, not @%s %s (use textureSampleLevel for explicit LOD)",
							t.text, stage, fnName)
					} else if len(branchBraceDepths) > 0 && stage == "fragment" {
						hint := "move outside conditional control flow"
						if strings.HasPrefix(t.text, "textureSample") {
							hint = "use textureSampleLevel(..., 0.0) or move outside conditional control flow"
						}
						c.addWarn("WGSL3004", t, "%s() called inside conditional block in %s — WGSL requires uniform control flow (%s)",
							t.text, fnName, hint)
					}
				}
			case "workgroupBarrier", "storageBarrier", "textureBarrier":
				if i+1 < n && c.toks[i+1].kind == tokPunct && c.toks[i+1].text == "(" {
					if stage == "vertex" || stage == "fragment" {
						c.addErr("WGSL3003", t, "%s() is only valid in @compute shaders, not @%s %s", t.text, stage, fnName)
					}
				}
			}
		}
		i++
	}
	return i
}

// usage is the resource count of one scope: the whole module, or the
// resources one entry point reaches.
type usage struct {
	storage, uniform, sampled, storageTex, samplers, workgroup int
}

func (u *usage) add(r resource) {
	switch r.kind {
	case resStorage:
		u.storage++
	case resUniform:
		u.uniform++
	case resTexture:
		u.sampled++
	case resStorageTexture:
		u.storageTex++
	case resSampler:
		u.samplers++
	case resWorkgroup:
		u.workgroup += r.bytes
	}
}

// reachable returns the module-scope resources an entry point uses, directly
// or through the functions it calls. It matches identifiers by name, so a
// local that shadows a module-scope name counts as a use (an over-count).
func (c *checker) reachable(entry string) []resource {
	seen := map[string]bool{}
	used := map[string]bool{}
	var walk func(name string)
	walk = func(name string) {
		if seen[name] {
			return
		}
		seen[name] = true
		info := c.funcs[name]
		if info == nil {
			return
		}
		for id := range info.idents {
			used[id] = true
			walk(id)
		}
	}
	walk(entry)
	var out []resource
	for _, r := range c.resources {
		if r.name != "" && used[r.name] {
			out = append(out, r)
		}
	}
	return out
}

func (c *checker) checkBudgets() {
	if len(c.entries) <= 1 {
		// Zero or one entry point: every resource counts, as in a module
		// whose only entry point uses all of it.
		var u usage
		for _, r := range c.resources {
			u.add(r)
		}
		c.checkUsage(u, token{line: 1, col: 1}, "module declares")
		c.checkDuplicateBindings(c.resources, "")
		return
	}
	for _, e := range c.entries {
		res := c.reachable(e.name)
		var u usage
		for _, r := range res {
			u.add(r)
		}
		who := fmt.Sprintf("entry point %q", e.name)
		c.checkUsage(u, e.tok, who+" uses")
		c.checkDuplicateBindings(res, who)
	}
}

func (c *checker) checkUsage(u usage, anchor token, subject string) {
	l := c.limits
	if u.storage > l.MaxStorageBuffersPerStage {
		c.addErr("WGSL2001", anchor, "%s %d storage buffers, exceeding WebGPU baseline limit of %d per stage", subject, u.storage, l.MaxStorageBuffersPerStage)
	}
	if u.uniform > l.MaxUniformBuffersPerStage {
		c.addErr("WGSL2002", anchor, "%s %d uniform buffers, exceeding WebGPU baseline limit of %d per stage", subject, u.uniform, l.MaxUniformBuffersPerStage)
	}
	if u.sampled > l.MaxSampledTexturesPerStage {
		c.addErr("WGSL2003", anchor, "%s %d sampled textures, exceeding WebGPU baseline limit of %d per stage", subject, u.sampled, l.MaxSampledTexturesPerStage)
	}
	if u.samplers > l.MaxSamplersPerStage {
		c.addErr("WGSL2004", anchor, "%s %d samplers, exceeding WebGPU baseline limit of %d per stage", subject, u.samplers, l.MaxSamplersPerStage)
	}
	if u.workgroup > l.MaxComputeWorkgroupStorageBytes {
		c.addErr("WGSL2005", anchor, "%s %d bytes of var<workgroup> shared memory, exceeding WebGPU baseline limit of %d bytes", subject, u.workgroup, l.MaxComputeWorkgroupStorageBytes)
	}
	if u.storageTex > l.MaxStorageTexturesPerStage {
		c.addErr("WGSL2007", anchor, "%s %d storage textures, exceeding WebGPU baseline limit of %d per stage", subject, u.storageTex, l.MaxStorageTexturesPerStage)
	}
}

// checkDuplicateBindings reports two resources in res that share a
// @group/@binding pair. who names the entry point, or is empty for a
// module-wide check.
func (c *checker) checkDuplicateBindings(res []resource, who string) {
	first := map[bindingCoord]token{}
	for _, r := range res {
		if !r.hasCoord {
			continue
		}
		if prev, dup := first[r.coord]; dup {
			scope := ""
			if who != "" {
				scope = " in " + who
			}
			c.addErr("WGSL1003", r.tok, "duplicate resource binding @group(%d) @binding(%d)%s (previously bound at %d:%d)",
				r.coord.group, r.coord.binding, scope, prev.line, prev.col)
		} else {
			first[r.coord] = r.tok
		}
	}
}

func (c *checker) evalIntExpr(toks []token) (int, bool) {
	if len(toks) == 0 {
		return 0, false
	}
	if len(toks) == 1 {
		t := toks[0]
		if t.kind == tokNumber {
			return parseIntLit(t.text)
		}
		if t.kind == tokIdent {
			v, ok := c.constValues[t.text]
			return v, ok
		}
		return 0, false
	}
	// Support simple binary expressions like 64u * 12u or A + B.
	if len(toks) == 3 && toks[1].kind == tokPunct {
		l, lok := c.evalIntExpr(toks[0:1])
		r, rok := c.evalIntExpr(toks[2:3])
		if !lok || !rok {
			return 0, false
		}
		switch toks[1].text {
		case "+":
			return l + r, true
		case "-":
			return l - r, true
		case "*":
			return l * r, true
		case "/":
			if r != 0 {
				return l / r, true
			}
		}
	}
	return 0, false
}

func parseIntLit(s string) (int, bool) {
	s = strings.TrimSuffix(s, "u")
	s = strings.TrimSuffix(s, "i")
	if strings.ContainsAny(s, ".eEpP") {
		return 0, false
	}
	v, err := strconv.ParseInt(s, 0, 64)
	if err != nil {
		return 0, false
	}
	return int(v), true
}

func (c *checker) typeByteSize(toks []token) int {
	if len(toks) == 0 || toks[0].kind != tokIdent {
		return 4
	}
	name := toks[0].text
	switch name {
	case "f16":
		return 2
	case "f32", "i32", "u32", "bool":
		return 4
	case "vec2f", "vec2i", "vec2u":
		return 8
	case "vec2h":
		return 4
	case "vec3f", "vec3i", "vec3u", "vec4f", "vec4i", "vec4u":
		return 16
	case "vec3h", "vec4h":
		return 8
	case "mat2x2f":
		return 16
	case "mat3x3f":
		return 48
	case "mat4x4f":
		return 64
	case "vec2", "vec3", "vec4", "atomic":
		inner := extractAngleArgs(toks)
		elem := 4
		if len(inner) > 0 && inner[0].kind == tokIdent && inner[0].text == "f16" {
			elem = 2
		}
		switch name {
		case "atomic":
			return elem
		case "vec2":
			return 2 * elem
		case "vec3", "vec4":
			return 4 * elem
		}
	case "array":
		inner := extractAngleArgs(toks)
		// Split top-level comma into elemType, count
		depth := 0
		comma := -1
		for idx, tok := range inner {
			if tok.kind == tokPunct {
				if tok.text == "<" {
					depth++
				} else if tok.text == ">" && depth > 0 {
					depth--
				} else if tok.text == "," && depth == 0 {
					comma = idx
					break
				}
			}
		}
		if comma > 0 && comma+1 < len(inner) {
			elemSize := c.typeByteSize(inner[:comma])
			if count, ok := c.evalIntExpr(inner[comma+1:]); ok && count > 0 {
				return elemSize * count
			}
		}
	}
	return 4
}

func extractAngleArgs(toks []token) []token {
	start := -1
	depth := 0
	for i, t := range toks {
		if t.kind == tokPunct && t.text == "<" {
			if depth == 0 {
				start = i + 1
			}
			depth++
		} else if t.kind == tokPunct && t.text == ">" {
			depth--
			if depth == 0 && start >= 0 {
				return toks[start:i]
			}
		}
	}
	return nil
}

func wgslForbiddenIdent(name string) (string, bool) {
	if wgslKeywords[name] {
		return "a WGSL keyword", true
	}
	if wgslReservedWords[name] {
		return "a WGSL reserved word (W3C WGSL §15.3)", true
	}
	return "", false
}

// W3C WGSL §15.2 Keywords (excluding context-dependent words where legal).
var wgslKeywords = map[string]bool{
	"alias":        true,
	"break":        true,
	"case":         true,
	"const":        true,
	"const_assert": true,
	"continue":     true,
	"continuing":   true,
	"default":      true,
	"diagnostic":   true,
	"discard":      true,
	"else":         true,
	"enable":       true,
	"false":        true,
	"fn":           true,
	"for":          true,
	"if":           true,
	"let":          true,
	"loop":         true,
	"override":     true,
	"requires":     true,
	"return":       true,
	"struct":       true,
	"switch":       true,
	"true":         true,
	"var":          true,
	"while":        true,
}

// W3C WGSL §15.3 Reserved Words. None of these may be declared as identifiers
// in conformant WebGPU/Dawn/Tint/Naga compilers.
var wgslReservedWords = map[string]bool{
	"NULL":             true,
	"Self":             true,
	"abstract":         true,
	"active":           true,
	"alignas":          true,
	"alignof":          true,
	"as":               true,
	"asm":              true,
	"asm_fragment":     true,
	"async":            true,
	"attribute":        true,
	"auto":             true,
	"await":            true,
	"become":           true,
	"cast":             true,
	"catch":            true,
	"class":            true,
	"co_await":         true,
	"co_return":        true,
	"co_yield":         true,
	"coherent":         true,
	"column_major":     true,
	"common":           true,
	"compile":          true,
	"compile_fragment": true,
	"concept":          true,
	"const_cast":       true,
	"consteval":        true,
	"constexpr":        true,
	"constinit":        true,
	"crate":            true,
	"debugger":         true,
	"decltype":         true,
	"delete":           true,
	"demote":           true,
	"demote_to_helper": true,
	"do":               true,
	"dynamic_cast":     true,
	"enum":             true,
	"explicit":         true,
	"export":           true,
	"extends":          true,
	"extern":           true,
	"external":         true,
	"fallthrough":      true,
	"filter":           true,
	"final":            true,
	"finally":          true,
	"friend":           true,
	"from":             true,
	"fxgroup":          true,
	"get":              true,
	"goto":             true,
	"groupshared":      true,
	"highp":            true,
	"impl":             true,
	"implements":       true,
	"import":           true,
	"inline":           true,
	"instanceof":       true,
	"interface":        true,
	"layout":           true,
	"lowp":             true,
	"macro":            true,
	"macro_rules":      true,
	"match":            true,
	"mediump":          true,
	"meta":             true,
	"mod":              true,
	"module":           true,
	"move":             true,
	"mut":              true,
	"mutable":          true,
	"namespace":        true,
	"new":              true,
	"nil":              true,
	"noexcept":         true,
	"noinline":         true,
	"nointerpolation":  true,
	"non_coherent":     true,
	"noncoherent":      true,
	"noperspective":    true,
	"null":             true,
	"nullptr":          true,
	"of":               true,
	"operator":         true,
	"package":          true,
	"packoffset":       true,
	"partition":        true,
	"pass":             true,
	"patch":            true,
	"pixelfragment":    true,
	"precise":          true,
	"precision":        true,
	"premerge":         true,
	"priv":             true,
	"protected":        true,
	"pub":              true,
	"public":           true,
	"readonly":         true,
	"ref":              true,
	"regardless":       true,
	"register":         true,
	"reinterpret_cast": true,
	"require":          true,
	"resource":         true,
	"restrict":         true,
	"self":             true,
	"set":              true,
	"shared":           true,
	"sizeof":           true,
	"smooth":           true,
	"snorm":            true,
	"static":           true,
	"static_assert":    true,
	"static_cast":      true,
	"std":              true,
	"subroutine":       true,
	"super":            true,
	"target":           true,
	"template":         true,
	"this":             true,
	"thread_local":     true,
	"throw":            true,
	"trait":            true,
	"try":              true,
	"type":             true,
	"typedef":          true,
	"typeid":           true,
	"typename":         true,
	"typeof":           true,
	"union":            true,
	"unless":           true,
	"unorm":            true,
	"unsafe":           true,
	"unsized":          true,
	"use":              true,
	"using":            true,
	"varying":          true,
	"virtual":          true,
	"volatile":         true,
	"wgsl":             true,
	"where":            true,
	"with":             true,
	"writeonly":        true,
	"yield":            true,
}
