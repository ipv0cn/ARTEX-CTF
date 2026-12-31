package sandbox

import (
	"fmt"
	"strings"
)

// isValidTaskID reports whether id is safe to use in a task directory path or
// an audit log filename: 1 to 64 characters from [A-Za-z0-9._-], starting with
// a letter or digit, and without consecutive dots.
func isValidTaskID(id string) bool {
	if len(id) == 0 || len(id) > 64 {
		return false
	}
	c0 := id[0]
	if !(c0 >= 'a' && c0 <= 'z' || c0 >= 'A' && c0 <= 'Z' || c0 >= '0' && c0 <= '9') {
		return false
	}
	for i := 1; i < len(id); i++ {
		c := id[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '.' || c == '-') {
			return false
		}
		if c == '.' && id[i-1] == '.' {
			return false
		}
	}
	return true
}

// ValidateTaskID verifies a task ID is safe to use in a task directory path or
// an audit log filename.
func ValidateTaskID(id string) error {
	id = strings.TrimSpace(id)
	if !isValidTaskID(id) {
		return fmt.Errorf("%w: invalid task id %q", ErrBadRequest, id)
	}
	return nil
}
