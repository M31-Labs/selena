package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"m31labs.dev/selena/wgslcheck"
)

func checkWGSL(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: selena check-wgsl <file.wgsl...> (use '-' for stdin)")
	}
	var failed []string
	for _, path := range args {
		var data []byte
		var err error
		label := path
		if path == "-" {
			label = "<stdin>"
			data, err = io.ReadAll(os.Stdin)
		} else {
			data, err = os.ReadFile(path)
		}
		if err != nil {
			return err
		}
		res := wgslcheck.Validate(string(data))
		for _, d := range res.Diagnostics {
			fmt.Fprintf(os.Stderr, "%s:%s\n", label, d.String())
		}
		if !res.OK() {
			failed = append(failed, label)
			continue
		}
		s := res.Stats
		fmt.Printf("ok: %s — storage=%d/8 uniform=%d/12 textures=%d/16 samplers=%d/16 workgroup=%d/16384B entries=%d\n",
			label, s.StorageBuffers, s.UniformBuffers, s.SampledTextures, s.Samplers, s.WorkgroupMemoryBytes, len(s.EntryPoints))
	}
	if len(failed) > 0 {
		return fmt.Errorf("wgslcheck failed for %d file(s): %s", len(failed), strings.Join(failed, ", "))
	}
	return nil
}
