package lower

import (
	"errors"
	"testing"

	"m31labs.dev/selena/hir"
	"m31labs.dev/selena/ir"
)

func TestValidateAuthorNameRejectsGeneratedSurfaceOutputs(t *testing.T) {
	// Every generated selenaOut_<field> local, v1 fields and v2 extras alike.
	for _, f := range ir.SurfaceV2Fields() {
		name := surfaceOutputPrefix + f.Name
		err := validateAuthorName("let", name, hir.Span{})
		if err == nil {
			t.Errorf("validateAuthorName(%q) succeeded, want %s", name, CodeReservedName)
			continue
		}
		var de *DiagnosticError
		if !errors.As(err, &de) || de.Code != CodeReservedName {
			t.Errorf("validateAuthorName(%q) error = %v, want code %s", name, err, CodeReservedName)
		}
	}
	// The reported collision: a v2 extra (sheenColor) output local.
	if _, ok := reservedBackendName("selenaOut_sheenColor"); !ok {
		t.Error(`reservedBackendName("selenaOut_sheenColor") not reserved, want reserved`)
	}
	for _, extra := range ir.SurfaceV2ExtraFields {
		if _, ok := reservedBackendName(surfaceOutputPrefix + extra.Name); !ok {
			t.Errorf("v2 extra output %q not reserved", surfaceOutputPrefix+extra.Name)
		}
	}
}

func TestValidateAuthorNameAllowsNonCollidingNames(t *testing.T) {
	for _, name := range []string{
		"selenaOut_foo",
		"selenaOut_sheenColor1",
		"selenaOut_",
		"selenaout_sheenColor",
		"selenaOut",
		"sheenColor", // bare v2 field name is not a generated local
		"my_selenaOut_sheenColor",
		"color",
	} {
		if reason, ok := reservedBackendName(name); ok {
			t.Errorf("reservedBackendName(%q) = %q, want not reserved", name, reason)
		}
		if err := validateAuthorName("let", name, hir.Span{}); err != nil {
			t.Errorf("validateAuthorName(%q) = %v, want nil", name, err)
		}
	}
}
