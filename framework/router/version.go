package router

import "strings"

// Version creates a version-prefixed sub-router (e.g. "v1" -> "/api/v1").
func Version[H any](r Router[H], version string, fn func(Router[H])) {
	cleanVersion := strings.Trim(version, "/")
	if !strings.HasPrefix(cleanVersion, "v") {
		cleanVersion = "v" + cleanVersion
	}
	sub := NewGroup(r, "/api/"+cleanVersion)
	fn(sub)
}
