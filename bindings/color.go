package bindings

import "fmt"

// ParseHexColor decodes a hex color string to components in [0..1]
//
//	#rgb        channels=3, alpha=1
//	#rgba       channels=4
//	#rrggbb     channels=3, alpha=1
//	#rrggbbaa   channels=4
//
// Matching is case-insensitive. Short-form nibbles are duplicated, e.g.
// 'a' -> 0xaa. On success rgba always has alpha set: to the parsed alpha
// for channels==4, or 1.0 when alpha is omitted. On error the returned
// rgba and channels are zero.
//
// ParseHexColor performs pure byte-nibble arithmetic on the input string:
// it allocates nothing on the success path (no slices, copies, or parsing
// helpers), so it may be called in hot packing paths. Error formatting is
// deferred to the returned error's Error method.
func ParseHexColor(s string) (rgba [4]float32, channels int, err error) {
	if len(s) == 0 || s[0] != '#' {
		return rgba, 0, hexColorError{input: s, kind: hexColorErrMissingHash}
	}
	digits := s[1:]
	switch len(digits) {
	case 3, 4:
		for i := 0; i < len(digits); i++ {
			n, ok := hexNibble(digits[i])
			if !ok {
				return [4]float32{}, 0, hexColorError{input: s, kind: hexColorErrNonHex, bad: digits[i]}
			}
			c := n<<4 | n
			rgba[i] = float32(float64(c) / 255.0)
		}
		channels = len(digits)
	case 6, 8:
		channels = len(digits) / 2
		for i := 0; i < channels; i++ {
			hi, okHi := hexNibble(digits[2*i])
			if !okHi {
				return [4]float32{}, 0, hexColorError{input: s, kind: hexColorErrNonHex, bad: digits[2*i]}
			}
			lo, okLo := hexNibble(digits[2*i+1])
			if !okLo {
				return [4]float32{}, 0, hexColorError{input: s, kind: hexColorErrNonHex, bad: digits[2*i+1]}
			}
			c := hi<<4 | lo
			rgba[i] = float32(float64(c) / 255.0)
		}
	default:
		return [4]float32{}, 0, hexColorError{input: s, kind: hexColorErrBadLength}
	}
	if channels == 3 {
		rgba[3] = 1.0
	}
	return rgba, channels, nil
}

const (
	hexColorErrMissingHash uint8 = iota
	hexColorErrBadLength
	hexColorErrNonHex
)

// hexColorError carries just enough state to reproduce the historical
// parseHexColor error strings exactly, without formatting (and allocating)
// unless the caller actually inspects the error.
type hexColorError struct {
	input string
	bad   byte
	kind  uint8
}

func (e hexColorError) Error() string {
	switch e.kind {
	case hexColorErrMissingHash:
		return fmt.Sprintf("invalid hex color %q: must start with '#'", e.input)
	case hexColorErrBadLength:
		return fmt.Sprintf("invalid hex color %q: want #rgb, #rgba, #rrggbb or #rrggbbaa", e.input)
	default:
		return fmt.Sprintf("invalid hex color %q: non-hex character %q", e.input, rune(e.bad))
	}
}

// hexNibble converts a single ASCII hex digit to its nibble value using
// pure byte arithmetic.
func hexNibble(c byte) (byte, bool) {
	switch {
	case '0' <= c && c <= '9':
		return c - '0', true
	case 'a' <= c && c <= 'f':
		return c - 'a' + 10, true
	case 'A' <= c && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}
