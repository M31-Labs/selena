package parse

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
)

func TestParseIncrementalMatchesFullParse(t *testing.T) {
	original := []byte(`material M {
 param x : float = 1
 param y : float = 2
 surface(geo) -> color { return rgb(x, y, 0) }
}`)
	var session Session
	defer session.Close()

	if _, err := session.ParseIncremental(original, nil); err != nil {
		t.Fatal(err)
	}

	middle := bytes.Replace(original, []byte("= 1"), []byte("= 1.5"), 1)
	firstStart := bytes.Index(original, []byte("= 1")) + 2
	firstEdit := editFor(original, middle, firstStart, firstStart+1, firstStart+3)

	updated := bytes.Replace(middle, []byte("= 2"), []byte("= 2.5"), 1)
	secondStart := bytes.Index(middle, []byte("= 2")) + 2
	secondEdit := editFor(middle, updated, secondStart, secondStart+1, secondStart+3)

	got, err := session.ParseIncremental(updated, []Edit{firstEdit, secondEdit})
	if err != nil {
		t.Fatal(err)
	}
	want, err := Program(updated)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("incremental HIR differs from full parse:\ngot  %#v\nwant %#v", got, want)
	}

	unchanged, err := session.ParseIncremental(updated, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(unchanged, want) {
		t.Fatalf("unchanged session HIR differs from full parse:\ngot  %#v\nwant %#v", unchanged, want)
	}
}

func TestParseIncrementalFullEditFallbackMatchesFullParse(t *testing.T) {
	original := []byte(`material First {
 surface(geo) -> color { return rgb(1, 0, 0) }
}`)
	updated := []byte(`material Second {
 surface(geo) -> color { return rgb(0, 1, 0) }
}`)
	var session Session
	defer session.Close()
	if _, err := session.ParseIncremental(original, nil); err != nil {
		t.Fatal(err)
	}

	wholeFile := editFor(original, updated, 0, len(original), len(updated))
	got, err := session.ParseIncremental(updated, []Edit{wholeFile})
	if err != nil {
		t.Fatal(err)
	}
	want, err := Program(updated)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("full-edit fallback HIR differs from full parse:\ngot  %#v\nwant %#v", got, want)
	}
}

func TestParseIncrementalMissingEditsFallsBack(t *testing.T) {
	original := []byte(`material Before {
 surface(geo) -> color { return rgb(1, 0, 0) }
}`)
	updated := []byte(strings.Replace(string(original), "Before", "After", 1))
	var session Session
	defer session.Close()
	if _, err := session.ParseIncremental(original, nil); err != nil {
		t.Fatal(err)
	}

	got, err := session.ParseIncremental(updated, nil)
	if err != nil {
		t.Fatal(err)
	}
	want, err := Program(updated)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("fallback HIR differs from full parse:\ngot  %#v\nwant %#v", got, want)
	}
}

func editFor(oldSrc, newSrc []byte, start, oldEnd, newEnd int) Edit {
	return Edit{
		StartByte:   uint32(start),
		OldEndByte:  uint32(oldEnd),
		NewEndByte:  uint32(newEnd),
		StartPoint:  pointFor(oldSrc, start),
		OldEndPoint: pointFor(oldSrc, oldEnd),
		NewEndPoint: pointFor(newSrc, newEnd),
	}
}

func pointFor(src []byte, offset int) Point {
	var p Point
	for _, b := range src[:offset] {
		if b == '\n' {
			p.Row++
			p.Column = 0
		} else {
			p.Column++
		}
	}
	return p
}
