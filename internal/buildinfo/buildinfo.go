// Package buildinfo carries the build version shared by the CLI, the server
// binary and the HTTP API.
package buildinfo

// Version is the released version of CreateCode. It is a variable so release
// builds can set it with -ldflags -X.
var Version = "0.0.3"
