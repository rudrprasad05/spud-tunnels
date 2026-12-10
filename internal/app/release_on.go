//go:build release

package app

// ReleaseBuild is true for binaries built with -tags release. Release builds
// refuse SPUDSHELL_DEV_INSECURE_LISTEN.
const ReleaseBuild = true
