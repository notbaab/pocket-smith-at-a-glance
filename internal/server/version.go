package server

import "runtime/debug"

const shortHashLength = 7

func runningVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return describeVersion(nil)
	}
	return describeVersion(info.Settings)
}

func describeVersion(settings []debug.BuildSetting) string {
	var hash string
	var modified bool
	for _, s := range settings {
		switch s.Key {
		case "vcs.revision":
			hash = s.Value
		case "vcs.modified":
			modified = s.Value == "true"
		}
	}
	if hash == "" {
		return "unknown version"
	}
	hash = hash[:min(shortHashLength, len(hash))]
	if modified {
		return hash + " + uncommitted changes"
	}
	return hash
}
