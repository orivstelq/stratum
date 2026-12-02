package main

import (
	"runtime/debug"
)

var (
	buildVersion = "devel"
	buildCommit  = "unknown"
)

func versionLine() string {
	version, commit := buildVersion, buildCommit
	if info, ok := debug.ReadBuildInfo(); ok {
		if version == "devel" && info.Main.Version != "" && info.Main.Version != "(devel)" {
			version = info.Main.Version
		}
		if commit == "unknown" {
			dirty := false
			for _, setting := range info.Settings {
				switch setting.Key {
				case "vcs.revision":
					commit = setting.Value
				case "vcs.modified":
					dirty = setting.Value == "true"
				}
			}
			if commit != "unknown" && dirty {
				commit += "-dirty"
			}
		}
	}
	return "stratum " + version + " (commit " + commit + ")"
}
