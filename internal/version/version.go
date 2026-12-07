// Package version carries build metadata injected with -ldflags.
package version

var (
	// Version is the release tag or "dev".
	Version = "dev"
	// Commit is the source revision.
	Commit = "unknown"
)
