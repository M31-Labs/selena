package ir

// FragmentColorCount counts color attachments, excluding the depth builtin.
func (m Module) FragmentColorCount() int {
	n := 0
	for _, o := range m.FragmentOutputs {
		if !o.Depth {
			n++
		}
	}
	return n
}

func (m Module) WritesFragmentDepth() bool {
	for _, o := range m.FragmentOutputs {
		if o.Depth {
			return true
		}
	}
	return false
}

// GLSLFragmentOutputsUnsupported explains the WebGL 1 integer-attachment limit.
func GLSLFragmentOutputsUnsupported(m Module) string {
	for _, o := range m.FragmentOutputs {
		if o.Type == Int || o.Type == Uint {
			return "integer fragment outputs require WGSL, GLES (WebGL 2), or Metal; GLSL ES 1.00 (WebGL 1) cannot write integer attachments"
		}
	}
	return ""
}
