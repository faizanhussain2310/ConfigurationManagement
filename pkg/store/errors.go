package store

import "errors"

// ErrVersionConflict is returned by UpdateRule when the caller's expected version
// does not match the current row version (optimistic locking — GAP-003).
var ErrVersionConflict = errors.New("version conflict: rule was modified by someone else")
