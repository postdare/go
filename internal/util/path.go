package util

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// SafePathInDir resolves a path and refuses it unless it stays under a base
// directory.
//
// A path that names a file outside the directory it is supposed to be in
// would let whoever holds it read or write something they were never given:
// the base directory is the boundary, and a path that escapes it is refused
// rather than clamped.
//
// Symlinks are resolved where they exist, because a link inside the base
// directory can still point out of it. A path that does not exist yet cannot
// be resolved, and is checked as it was written.
func SafePathInDir(path string, baseDir string) (string, error) {
	if path == "" {
		return "", fmt.Errorf("path is empty")
	}
	if !filepath.IsAbs(path) || !filepath.IsAbs(baseDir) {
		return "", fmt.Errorf("path and base directory must be absolute")
	}
	cleanPath := filepath.Clean(path)
	cleanBase := filepath.Clean(baseDir)
	rel, err := filepath.Rel(cleanBase, cleanPath)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("path must stay under %s", cleanBase)
	}
	if resolvedPath, err := filepath.EvalSymlinks(cleanPath); err == nil {
		if resolvedBase, baseErr := filepath.EvalSymlinks(cleanBase); baseErr == nil {
			rel, err := filepath.Rel(resolvedBase, resolvedPath)
			if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
				return "", fmt.Errorf("resolved path must stay under %s", resolvedBase)
			}
			return resolvedPath, nil
		}
	}
	return cleanPath, nil
}
