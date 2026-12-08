package commands

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/ishubhamsingh2e/bourbon/cli/internal/config"
	"github.com/spf13/cobra"
)

func configureGroup(cmd *cobra.Command, groupID, example string) {
	if groupID != "" {
		cmd.GroupID = groupID
	}
	cmd.Example = example
	cmd.Args = cobra.NoArgs
	cmd.RunE = func(c *cobra.Command, _ []string) error {
		return c.Help()
	}
}

func isInteractiveInput(cmd *cobra.Command, forceInteractive bool) bool {
	if forceInteractive {
		return true
	}
	in := cmd.InOrStdin()
	if in == nil {
		return false
	}
	if f, ok := in.(*os.File); ok {
		info, err := f.Stat()
		if err != nil {
			return false
		}
		return (info.Mode() & os.ModeCharDevice) != 0
	}
	return true
}

func promptLine(r *bufio.Reader, out io.Writer, label, defaultVal string) (string, error) {
	if defaultVal != "" {
		_, _ = fmt.Fprintf(out, "%s [%s]: ", label, defaultVal)
	} else {
		_, _ = fmt.Fprintf(out, "%s: ", label)
	}

	line, err := r.ReadString('\n')
	trimmed := strings.TrimSpace(line)
	if trimmed != "" {
		return trimmed, nil
	}
	if defaultVal != "" {
		return defaultVal, nil
	}
	if err != nil && err != io.EOF {
		return "", err
	}
	return "", nil
}

func promptChoice(r *bufio.Reader, out io.Writer, label string, options []string, defaultVal string) (string, error) {
	if defaultVal == "" && len(options) > 0 {
		defaultVal = options[0]
	}
	_, _ = fmt.Fprintf(out, "%s (%s) [%s]: ", label, strings.Join(options, "/"), defaultVal)

	line, err := r.ReadString('\n')
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		if err != nil && err != io.EOF && defaultVal == "" {
			return "", err
		}
		return defaultVal, nil
	}
	if slices.Contains(options, trimmed) {
		return trimmed, nil
	}
	for _, opt := range options {
		if strings.EqualFold(opt, trimmed) {
			return opt, nil
		}
	}
	return trimmed, nil
}

func promptConfirm(r *bufio.Reader, out io.Writer, label string, defaultYes bool) bool {
	defHint := "y/N"
	if defaultYes {
		defHint = "Y/n"
	}
	_, _ = fmt.Fprintf(out, "%s [%s]: ", label, defHint)
	line, _ := r.ReadString('\n')
	ans := strings.ToLower(strings.TrimSpace(line))
	if ans == "" {
		return defaultYes
	}
	return ans == "y" || ans == "yes"
}

func resolveNameOrPrompt(cmd *cobra.Command, args []string, forceInteractive bool, label, exampleVal string) (string, error) {
	if len(args) > 0 && strings.TrimSpace(args[0]) != "" && !forceInteractive {
		return strings.TrimSpace(args[0]), nil
	}

	defaultName := ""
	if len(args) > 0 {
		defaultName = strings.TrimSpace(args[0])
	}

	if !isInteractiveInput(cmd, forceInteractive) {
		return "", fmt.Errorf("missing required argument <%s> (pass a name or run with --interactive in a terminal)", label)
	}

	reader := bufio.NewReader(cmd.InOrStdin())
	hint := label
	if exampleVal != "" {
		hint = fmt.Sprintf("%s (e.g. %s)", label, exampleVal)
	}
	name, err := promptLine(reader, cmd.OutOrStdout(), hint, defaultName)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(name) == "" {
		return "", fmt.Errorf("%s cannot be empty", label)
	}
	return strings.TrimSpace(name), nil
}

func completeFrom(values ...string) func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	return func(_ *cobra.Command, _ []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		out := make([]string, 0, len(values))
		for _, v := range values {
			if strings.HasPrefix(v, toComplete) {
				out = append(out, v)
			}
		}
		return out, cobra.ShellCompDirectiveNoFileComp
	}
}

func completeComponentNames(_ *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	rootDir, manifest, err := config.FindProjectRoot(".")
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}

	srcDir := manifest.Paths.SourceDir
	if srcDir == "" {
		srcDir = filepath.Join("internal", "modules")
	}
	entries, err := os.ReadDir(filepath.Join(rootDir, filepath.FromSlash(srcDir)))
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}

	var suggestions []string
	for _, ent := range entries {
		name := ent.Name()
		if ent.IsDir() {
			if strings.HasPrefix(name, toComplete) {
				suggestions = append(suggestions, name)
			}
			continue
		}
		if strings.HasSuffix(name, ".go") {
			stem := strings.TrimSuffix(name, ".go")
			for _, suffix := range []string{"_controller", "_service", "_repository", "_routes", "_test"} {
				stem = strings.TrimSuffix(stem, suffix)
			}
			if stem != "" && strings.HasPrefix(stem, toComplete) && !slices.Contains(suggestions, stem) {
				suggestions = append(suggestions, stem)
			}
		}
	}
	sort.Strings(suggestions)
	return suggestions, cobra.ShellCompDirectiveNoFileComp
}

func completeMigrationNames(_ *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	_, migDir, _ := resolveMigrationsDir("")
	entries, err := os.ReadDir(migDir)
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}

	var suggestions []string
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".go") || strings.HasSuffix(ent.Name(), "_test.go") {
			continue
		}
		if strings.HasPrefix(ent.Name(), toComplete) {
			suggestions = append(suggestions, ent.Name())
		}
	}
	return suggestions, cobra.ShellCompDirectiveNoFileComp
}
