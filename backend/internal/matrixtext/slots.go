// Package matrixtext defines the text parts shared by button widgets, styles and bindings.
package matrixtext

import "slices"

var Names = [...]string{"text", "text2", "text3", "text4"}

func Index(name string) int   { return slices.Index(Names[:], name) }
func IsText(name string) bool { return Index(name) >= 0 }

func HasExtra(fields map[string]any) bool {
	for _, name := range Names[1:] {
		if fields[name] != nil {
			return true
		}
	}
	return false
}
