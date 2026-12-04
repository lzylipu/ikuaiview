// Package version carries the build version string.
//
// The Docker build overwrites this file with a const taken from the repository
// VERSION file, so /api/health always reports the version that is running.
// A plain `go build` keeps the "dev" default.
package version

// Version is replaced by the Docker build (see Dockerfile).
var Version = "dev"
