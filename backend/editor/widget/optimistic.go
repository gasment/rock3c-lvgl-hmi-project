package widget

import "fmt"

// OptimisticSelection checks the author's keys before timeout defaults are
// applied. Explicit false lets a configuration retain a timeout while disabled.
func OptimisticSelection(config map[string]any) (bool, error) {
	if raw, explicit := config["optimistic"]; explicit {
		enabled, ok := raw.(bool)
		if !ok {
			return false, fmt.Errorf("optimistic 需要布尔值")
		}
		return enabled, nil
	}
	_, configured := config["sync_timeout"]
	return configured, nil
}
