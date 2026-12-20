package parse

import (
	"bytes"
	"fmt"

	gts "github.com/odvcencio/gotreesitter"
	walk "github.com/odvcencio/gotreesitter/taproot/walk"

	"m31labs.dev/selena/hir"
)

// Point is a zero-based row and byte-column source position, matching
// tree-sitter's point convention.
type Point struct {
	Row    uint32
	Column uint32
}

// Edit describes one source replacement. Byte offsets are measured in bytes;
// points are zero-based and columns count bytes. Multiple edits are applied in
// order, with each edit's offsets referring to the source after earlier edits.
type Edit struct {
	StartByte   uint32
	OldEndByte  uint32
	NewEndByte  uint32
	StartPoint  Point
	OldEndPoint Point
	NewEndPoint Point
}

// Session retains a syntax tree and the source it describes so callers can
// reparse edited source without changing the behavior of Program.
type Session struct {
	source []byte
	tree   *gts.Tree
}

// Close releases the retained syntax tree, if any. A Session may be reused
// after Close; its next parse starts from a fresh tree.
func (s *Session) Close() {
	if s == nil {
		return
	}
	if s.tree != nil {
		s.tree.Release()
	}
	s.tree = nil
	s.source = nil
}

// ParseIncremental parses src and returns its HIR program. When edits describe
// the changes from the preceding source, the retained tree is edited and used
// as the basis of the next parse. Invalid, absent, or whole-file edits safely
// fall back to a fresh parse. An unchanged source reuses the retained tree.
func (s *Session) ParseIncremental(src []byte, edits []Edit) (hir.Program, error) {
	if s == nil {
		return hir.Program{}, fmt.Errorf("nil parse session")
	}

	if s.tree != nil && bytes.Equal(src, s.source) {
		return programFromTree(s.tree, src)
	}

	pool, _, err := parserPool()
	if err != nil {
		return hir.Program{}, fmt.Errorf("load selena language: %w", err)
	}

	if s.tree == nil || !validIncrementalEdits(s.source, src, edits) || isFullEdit(s.source, src, edits) {
		return s.parseFresh(pool, src)
	}

	oldTree := s.tree
	for _, edit := range edits {
		oldTree.Edit(gts.InputEdit{
			StartByte:   edit.StartByte,
			OldEndByte:  edit.OldEndByte,
			NewEndByte:  edit.NewEndByte,
			StartPoint:  gts.Point{Row: edit.StartPoint.Row, Column: edit.StartPoint.Column},
			OldEndPoint: gts.Point{Row: edit.OldEndPoint.Row, Column: edit.OldEndPoint.Column},
			NewEndPoint: gts.Point{Row: edit.NewEndPoint.Row, Column: edit.NewEndPoint.Column},
		})
	}
	result, err := pool.ParseWith(src, gts.WithOldTree(oldTree))
	tree := result.Tree
	if err != nil || tree == nil {
		// Editing the old tree is destructive, so don't leave a half-edited tree
		// in the session if incremental parsing fails.
		if tree != nil && tree != oldTree {
			tree.Release()
		}
		oldTree.Release()
		s.tree = nil
		s.source = nil
		return s.parseFresh(pool, src)
	}
	if tree != oldTree {
		oldTree.Release()
	}
	s.tree = tree
	s.source = bytes.Clone(src)
	return programFromTree(tree, src)
}

func (s *Session) parseFresh(pool *gts.ParserPool, src []byte) (hir.Program, error) {
	tree, err := pool.Parse(src)
	if err != nil || tree == nil {
		if tree != nil {
			tree.Release()
		}
		if s.tree != nil {
			s.tree.Release()
		}
		s.tree = nil
		s.source = nil
		if err != nil {
			return hir.Program{}, fmt.Errorf("parse: %w", err)
		}
		return hir.Program{}, &Error{Message: "parser returned no syntax tree"}
	}
	if s.tree != nil && s.tree != tree {
		s.tree.Release()
	}
	s.tree = tree
	s.source = bytes.Clone(src)
	return programFromTree(tree, src)
}

func programFromTree(tree *gts.Tree, src []byte) (hir.Program, error) {
	_, lang, err := parserPool()
	if err != nil {
		return hir.Program{}, fmt.Errorf("load selena language: %w", err)
	}
	w := &walker{Walker: walk.NewWalker(lang, src)}
	root := tree.RootNode()
	if root == nil || tree.ParseStoppedEarly() || root.HasErrorOrMissing() {
		return hir.Program{}, syntaxError(w, root)
	}
	var p hir.Program
	for i := 0; i < root.NamedChildCount(); i++ {
		c := root.NamedChild(i)
		switch w.Type(c) {
		case "material":
			m, err := w.material(c)
			if err != nil {
				return p, err
			}
			p.Materials = append(p.Materials, m)
		case "fn_decl":
			fd, err := w.funcDecl(c)
			if err != nil {
				return p, err
			}
			p.Funcs = append(p.Funcs, fd)
		}
	}
	return p, nil
}

func validIncrementalEdits(oldSrc, newSrc []byte, edits []Edit) bool {
	if len(edits) == 0 {
		return false
	}
	oldLength := int64(len(oldSrc))
	newLength := oldLength
	for _, edit := range edits {
		start, oldEnd, newEnd := int64(edit.StartByte), int64(edit.OldEndByte), int64(edit.NewEndByte)
		if start < 0 || start > oldLength || oldEnd < start || oldEnd > oldLength || newEnd < start {
			return false
		}
		newLength += newEnd - oldEnd
		oldLength = newLength
	}
	return newLength == int64(len(newSrc))
}

func isFullEdit(oldSrc, newSrc []byte, edits []Edit) bool {
	return len(edits) == 1 && edits[0].StartByte == 0 &&
		edits[0].OldEndByte == uint32(len(oldSrc)) &&
		edits[0].NewEndByte == uint32(len(newSrc))
}
