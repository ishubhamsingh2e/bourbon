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

func seedLocalGoSum(targetDir, sumPath string) {
	data, err := os.ReadFile(sumPath)
	if err != nil || len(data) == 0 {
		return
	}
	destPath := filepath.Join(targetDir, "go.sum")
	existing, _ := os.ReadFile(destPath)
	seen := make(map[string]bool)
	var out strings.Builder
	for _, line := range strings.Split(string(existing), "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" && !seen[trimmed] {
			seen[trimmed] = true
			out.WriteString(trimmed)
			out.WriteByte('\n')
		}
	}
	for _, line := range strings.Split(string(data), "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" && !seen[trimmed] {
			seen[trimmed] = true
			out.WriteString(trimmed)
			out.WriteByte('\n')
		}
	}
	_ = os.WriteFile(destPath, []byte(out.String()), 0644)
}

func seedLocalGoModIndirects(targetDir string, modPaths ...string) {
	destPath := filepath.Join(targetDir, "go.mod")
	curBytes, err := os.ReadFile(destPath)
	if err != nil {
		return
	}
	cur := string(curBytes)
	var extra []string
	seen := make(map[string]bool)

	for _, mp := range modPaths {
		data, readErr := os.ReadFile(mp)
		if readErr != nil {
			continue
		}
		inRequire := false
		for _, rawLine := range strings.Split(string(data), "\n") {
			line := strings.TrimSpace(rawLine)
			if strings.HasPrefix(line, "require (") {
				inRequire = true
				continue
			}
			if inRequire && line == ")" {
				inRequire = false
				continue
			}
			var depLine string
			if strings.HasPrefix(line, "require ") && !strings.Contains(line, "(") {
				depLine = strings.TrimSpace(strings.TrimPrefix(line, "require "))
			} else if inRequire && line != "" && !strings.HasPrefix(line, "//") {
				depLine = line
			}
			if depLine == "" {
				continue
			}
			fields := strings.Fields(depLine)
			if len(fields) < 2 {
				continue
			}
			modName := fields[0]
			if strings.HasPrefix(modName, "github.com/ishubhamsingh2e/bourbon/") {
				continue
			}
			if strings.Contains(cur, modName) || seen[modName] {
				continue
			}
			seen[modName] = true
			extra = append(extra, fmt.Sprintf("\t%s %s // indirect", fields[0], fields[1]))
		}
	}

	if len(extra) == 0 {
		return
	}
	updated := strings.TrimRight(cur, "\n") + "\n\nrequire (\n" + strings.Join(extra, "\n") + "\n)\n"
	_ = os.WriteFile(destPath, []byte(updated), 0644)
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
