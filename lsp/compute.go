package lsp

import (
	"bytes"
	"regexp"
	"strconv"
	"strings"

	"m31labs.dev/selena/pipeline"
)

type computeAnalysis struct {
	material []byte
	blocks   []pipeline.ComputeBlock
	symbols  map[string]symbol
}

// analyzeCompute checks standalone .elio files and embedded compute blocks.
// Keep the original document for offsets, and isolate the material parser and
// library discovery from compute names, even if a kernel has an error.
func (a *analysis) analyzeCompute(standalone bool) []byte {
	var material, kernels []byte
	var blocks []pipeline.ComputeBlock
	if standalone {
		kernels = a.src
		blocks = []pipeline.ComputeBlock{{End: len(a.src) + 1}}
	} else {
		if !bytes.Contains(a.src, []byte("compute")) {
			return a.src
		}
		var err error
		material, kernels, blocks, err = pipeline.SplitWithBlocks(a.src)
		if err != nil {
			a.parseErr = err
			a.computeDiagnostic(err.Error(), 0)
			return nil
		}
		if kernels == nil {
			return material
		}
	}
	a.compute = &computeAnalysis{material: material, blocks: blocks, symbols: computeSymbols(kernels)}
	if _, err := pipeline.ParseCompute(kernels); err != nil {
		for _, msg := range strings.Split(err.Error(), "\n") {
			a.computeDiagnostic(msg, blocks[0].Start)
		}
	}
	return material
}

func (a *analysis) inCompute(offset int) bool {
	if a.compute != nil {
		for _, b := range a.compute.blocks {
			if b.Start <= offset && offset < b.End {
				return true
			}
		}
	}
	return false
}

// The compute parser and checker report 1-based byte positions, sometimes
// after a kernel name. Convert the byte offset to LSP UTF-16 coordinates.
var computePosition = regexp.MustCompile(`(?:^|: )([0-9]+):([0-9]+):`)
var computeSubject = regexp.MustCompile(`(?:kernel|binding|struct|constant) "([A-Za-z_][A-Za-z_0-9]*)"`)

func (a *analysis) computeDiagnostic(msg string, at int) {
	if match := computePosition.FindStringSubmatch(msg); match != nil {
		line, _ := strconv.Atoi(match[1])
		column, _ := strconv.Atoi(match[2])
		at = offsetAt(a.src, Position{Line: line - 1})
		at = min(len(a.src), at+column-1)
	} else if match := computeSubject.FindStringSubmatch(msg); a.compute != nil && match != nil {
		if s, ok := a.compute.symbols[match[1]]; ok {
			at = s.DeclStart
		}
	}
	end := at
	for end < len(a.src) && isIdentByte(a.src[end]) {
		end++
	}
	if end == at && end < len(a.src) {
		end++
	}
	a.add(Diagnostic{Source: "selena", Severity: SeverityError, Range: rangeOf(a.src, at, end), Message: msg})
}

// Index module declarations independently of semantic success so editing one
// incomplete statement doesn't disable navigation in the rest of the module.
// The compute IR carries statement locations but no declaration locations.
var computeDecl = regexp.MustCompile(`(?:@\s*workgroup\s*\([^)]*\)\s*kernel|@\s*group\s*\([^)]*\)\s*@\s*binding\s*\([^)]*\)\s*(?:texture|uniform|storage(?:\s+(?:read_write|read|write))?)|\bstruct|\bconst)\s+([A-Za-z_][A-Za-z_0-9]*)[^;{}]*`)

func computeSymbols(src []byte) map[string]symbol {
	text := stripComments(src)
	out := map[string]symbol{}
	for _, m := range computeDecl.FindAllSubmatchIndex(text, -1) {
		name := string(text[m[2]:m[3]])
		detail := strings.Join(strings.Fields(string(text[m[0]:m[1]])), " ")
		out[name] = symbol{Name: name, DeclStart: m[2], DeclEnd: m[3], Hover: "```selena\n" + detail + "\n```"}
	}
	return out
}

func (a *analysis) computeCompletions(offset int) []CompletionItem {
	start := offset
	for start > 0 && isIdentByte(a.src[start-1]) {
		start--
	}
	prefix := string(a.src[start:offset])
	var items []CompletionItem
	for _, name := range sortedKeys(a.compute.symbols) {
		if strings.HasPrefix(name, prefix) {
			s := a.compute.symbols[name]
			kind := CompletionVariable
			if strings.Contains(s.Hover, "@workgroup") {
				kind = CompletionFunction
			}
			if strings.Contains(s.Hover, "struct ") {
				kind = CompletionStruct
			}
			items = append(items, CompletionItem{Label: name, Kind: kind, Documentation: ptr(markdown(s.Hover))})
		}
	}
	for _, name := range []string{"group", "binding", "storage", "uniform", "texture", "read", "read_write", "write", "workgroup", "kernel", "global_invocation_id", "local_invocation_id", "workgroup_id", "struct", "const", "let", "var", "if", "else", "for", "while", "return", "break", "shared", "barrier"} {
		if strings.HasPrefix(name, prefix) {
			items = append(items, CompletionItem{Label: name, Kind: CompletionKeyword})
		}
	}
	return items
}
