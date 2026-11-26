//go:build !linux

package rsync

import "io/fs"

// The server only runs on Linux; other platforms can still generate OpenAPI.
func fileAttributes(fs.FileInfo) (int, int, uint32) { panic("rsync requires Linux") }
