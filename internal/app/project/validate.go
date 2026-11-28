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
