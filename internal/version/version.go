// Package version carries the build version string. It is overridden at build
// time via -ldflags "-X github.com/lzylipu/ikuaiview/internal/version.Version=…"
// so /api/health always reports the version that is actually running.
package version

// Version is replaced by the Docker build (see Dockerfile). "dev" means the
// binary was compiled without a version stamp.
var Version = "dev"
