// Package scene contains the reusable Kuda producer used by the -scene -web
// build. The CLI compiles these same sources with the selected shader package.
package scene

import "embed"

//go:embed batch.kd main.kd kuda.toml index.html
var Source embed.FS
