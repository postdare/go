package project

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/hellodeveye/postdare-go/internal/model"
	"github.com/hellodeveye/postdare-go/internal/util"
)

// validateProject refuses a project that could not be deployed from.
//
// Every rule here is a rule about the project alone: what it must be called,
// where it lives, and where its log is. The rules that need to look at other
// rows -- that the project key is free -- are left to the database's unique
// index, which is the only one that can answer them without a race.
func validateProject(project model.Project) error {
	if strings.TrimSpace(project.Name) == "" {
		return fmt.Errorf("name is required")
	}
	if strings.TrimSpace(project.ProjectKey) == "" {
		return fmt.Errorf("project_key is required")
	}
	if project.GitProvider != model.GitProviderGitee && project.GitProvider != model.GitProviderGitHub {
		return fmt.Errorf("git_provider must be gitee or github")
	}
	if strings.TrimSpace(project.AppDir) == "" {
		return fmt.Errorf("app_dir is required")
	}
	if !filepath.IsAbs(project.AppDir) {
		return fmt.Errorf("app_dir must be an absolute path")
	}
	if strings.TrimSpace(project.Branch) == "" {
		return fmt.Errorf("branch is required")
	}
	if strings.TrimSpace(project.RepoURL) != "" && !isHTTPURL(project.RepoURL) {
		return fmt.Errorf("repo_url must be an http(s) URL")
	}
	if project.AppLogPath != "" {
		if _, err := SafeProjectAppLogPath(project); err != nil {
			return err
		}
	}
	if err := validateProjectStages(project.Stages); err != nil {
		return err
	}
	return nil
}

// SafeProjectAppLogPath resolves the project's application log.
//
// The log has to sit under the project's own directory: a project that can
// name any path on the host could point its log at another application's
// secrets and have them read back through the API.
func SafeProjectAppLogPath(project model.Project) (string, error) {
	if project.AppLogPath == "" {
		return "", fmt.Errorf("app_log_path is empty")
	}
	return util.SafePathInDir(project.AppLogPath, project.AppDir)
}

// TailProjectAppLog reads the last lines of the project's application log.
//
// The path is resolved through SafeProjectAppLogPath first, so the log that
// comes back is the one the project's own rules allow -- a project that
// named a path outside its directory is refused rather than read. What is
// read is sanitised on the way out, so the log cannot write to the terminal
// of whoever is reading it.
func TailProjectAppLog(project model.Project, lines int) (string, error) {
	path, err := SafeProjectAppLogPath(project)
	if err != nil {
		return "", err
	}
	return util.TailFile(path, lines)
}

// isHTTPURL reports whether a string is an absolute http(s) URL. The project's
// repository address is read through the provider API, which speaks HTTP, so a
// scp-like or ssh address cannot be used for listing refs even if git itself
// could check it out.
func isHTTPURL(value string) bool {
	lower := strings.ToLower(strings.TrimSpace(value))
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}
