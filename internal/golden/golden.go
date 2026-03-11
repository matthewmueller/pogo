package golden

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/matthewmueller/diff"
)

var update = flag.Bool("update", false, "update the expected output")

// Test compares the actual output with the expected output. Use -update to
// update the expected output.
func Equal(actual, expectPath string) error {
	expect, err := os.ReadFile(expectPath)
	if err != nil {
		if os.IsNotExist(err) {
			if *update {
				if err := updateFile(expectPath, actual); err != nil {
					return fmt.Errorf("failed to update file %s: %v", expectPath, err)
				}
				return nil
			} else {
				return diff.String(actual, "")
			}
		}
		return fmt.Errorf("failed to read file %s: %v", expectPath, err)
	}
	if *update {
		if err := updateFile(expectPath, actual); err != nil {
			return fmt.Errorf("failed to update file %s: %v", expectPath, err)
		}
		return nil
	}
	return diff.String(actual, string(expect))
}

func updateFile(path string, actual string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(actual), 0644)
}
