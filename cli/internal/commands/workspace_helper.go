package commands

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// ensureGoWorkspace creates or updates a go.work file at rootDir referencing moduleDirs.
func ensureGoWorkspace(rootDir string, moduleDirs ...string) (string, error) {
	if len(moduleDirs) == 0 {
		moduleDirs = []string{"."}
	}

	workPath := filepath.Join(rootDir, "go.work")
	existingData, err := os.ReadFile(workPath)
	if err != nil {
		if !os.IsNotExist(err) {
			return "", fmt.Errorf("failed reading go.work: %w", err)
		}

		var b strings.Builder
		b.WriteString("go 1.26.0\n\nuse (\n")
		for _, dir := range moduleDirs {
			b.WriteString("\t" + filepath.ToSlash(dir) + "\n")
		}
		b.WriteString(")\n")

		if writeErr := os.WriteFile(workPath, []byte(b.String()), 0644); writeErr != nil {
			return "", fmt.Errorf("failed writing go.work: %w", writeErr)
		}
		return workPath, nil
	}

	content := string(existingData)
	missing := make([]string, 0, len(moduleDirs))
	for _, dir := range moduleDirs {
		slashDir := filepath.ToSlash(dir)
		if !containsUseEntry(content, slashDir) {
			missing = append(missing, slashDir)
		}
	}
	if len(missing) == 0 {
		return workPath, nil
	}

	var b strings.Builder
	b.WriteString(strings.TrimRight(content, "\n"))
	b.WriteString("\n\nuse (\n")
	for _, dir := range missing {
		b.WriteString("\t" + dir + "\n")
	}
	b.WriteString(")\n")

	if writeErr := os.WriteFile(workPath, []byte(b.String()), 0644); writeErr != nil {
		return "", fmt.Errorf("failed updating go.work: %w", writeErr)
	}
	return workPath, nil
}

func containsUseEntry(goWorkContent, target string) bool {
	lines := strings.Split(goWorkContent, "\n")
	candidates := []string{target, strings.TrimPrefix(target, "./")}
	for _, line := range lines {
		trimmed := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "use "))
		trimmed = strings.Trim(trimmed, `"'()`)
		if slices.Contains(candidates, trimmed) {
			return true
		}
	}
	return false
}
