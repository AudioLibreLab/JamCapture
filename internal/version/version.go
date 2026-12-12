// Package version tells which JamCapture is running.
package version

import "runtime/debug"

// release is set by the release build: -ldflags "-X .../internal/version.release=v0.1.1"
var release string

// String returns the version of this binary, "dev" for a local build.
func String() string {
	module := ""
	if info, ok := debug.ReadBuildInfo(); ok {
		module = info.Main.Version
	}
	return choose(release, module)
}

func choose(release, module string) string {
	if release != "" {
		return release
	}
	if module != "" && module != "(devel)" {
		return module // go install ...@version
	}
	return "dev"
}
