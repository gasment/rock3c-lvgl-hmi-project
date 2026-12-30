package release

import (
	_ "embed"
	"fmt"
	"strings"
)

//go:embed VERSION
var projectVersionFile string

type Versions struct {
	Frontend string
	Backend  string
}

func ProjectVersions() (Versions, error) {
	var versions Versions
	targets := map[string]*string{
		"frontend": &versions.Frontend,
		"backend":  &versions.Backend,
	}
	for _, line := range strings.Split(projectVersionFile, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		key, value, _ := strings.Cut(line, "=")
		target := targets[strings.TrimSpace(key)]
		value = strings.TrimSpace(value)
		if target == nil || *target != "" || value == "" {
			return Versions{}, fmt.Errorf("VERSION contains an invalid or duplicate entry: %q", line)
		}
		*target = value
	}
	if versions.Frontend == "" || versions.Backend == "" {
		return Versions{}, fmt.Errorf("VERSION must contain frontend and backend entries")
	}
	return versions, nil
}
