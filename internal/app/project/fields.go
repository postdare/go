package project

import (
	"fmt"

	"github.com/hellodeveye/postdare-go/internal/model"
)

// projectFieldNames are the fields a patch is allowed to change.
//
// The list is closed on purpose: a patch names the fields it changes, and a
// field that is not on this list is one nobody asked to change. An open list
// would let a patch write columns the API never meant to expose.
var projectFieldNames = map[string]bool{
	"name": true, "project_key": true, "git_provider": true, "branch": true,
	"repo_url": true, "app_dir": true, "rollback_cmd": true, "deploy_stages": true,
	"app_log_path": true, "webhook_secret": true,
	"auto_deploy_enabled": true,
}

// projectFieldAllowed reports whether a patch may change the named field.
//
// The rule is package-private: a caller asks by patching, and a field that
// may not change is simply not changed. Spelling the rule out here would let
// a caller keep its own copy of the list, and two copies of a list drift.
func projectFieldAllowed(key string) bool {
	return projectFieldNames[key]
}

// applyProjectUpdate writes one field of a patch onto the project.
//
// The value arrives as whatever JSON held, so it is checked before it is
// taken: a field that must be a string refuses anything else rather than
// storing a number where a name belongs.
func applyProjectUpdate(project *model.Project, key string, value interface{}) error {
	if key == "deploy_stages" {
		stages, err := parseProjectStages(value)
		if err != nil {
			return err
		}
		if err := preserveMaskedOutboundWebhookURLs(project.Stages, stages); err != nil {
			return err
		}
		project.Stages = stages
		return nil
	}
	stringValue := ""
	if key != "auto_deploy_enabled" {
		if value != nil {
			s, ok := value.(string)
			if !ok {
				return fmt.Errorf("%s must be a string", key)
			}
			stringValue = s
		}
	}
	switch key {
	case "name":
		project.Name = stringValue
	case "project_key":
		project.ProjectKey = stringValue
	case "git_provider":
		project.GitProvider = stringValue
	case "branch":
		project.Branch = stringValue
	case "repo_url":
		project.RepoURL = stringValue
	case "app_dir":
		project.AppDir = stringValue
	case "rollback_cmd":
		project.RollbackCmd = stringValue
	case "app_log_path":
		project.AppLogPath = stringValue
	case "webhook_secret":
		project.WebhookSecret = stringValue
	case "auto_deploy_enabled":
		v, ok := value.(bool)
		if !ok {
			return fmt.Errorf("auto_deploy_enabled must be a boolean")
		}
		project.AutoDeployEnabled = v
	}
	return nil
}

// projectUpdateValue reads the field back off the project for the database.
//
// The value that is written is the one on the project, not the one that came
// in the patch: the patch's value may have been a masked placeholder, and
// the project's holds what was actually resolved.
func projectUpdateValue(project model.Project, key string) interface{} {
	switch key {
	case "name":
		return project.Name
	case "project_key":
		return project.ProjectKey
	case "git_provider":
		return project.GitProvider
	case "branch":
		return project.Branch
	case "repo_url":
		return project.RepoURL
	case "app_dir":
		return project.AppDir
	case "rollback_cmd":
		return project.RollbackCmd
	case "deploy_stages":
		return project.Stages
	case "app_log_path":
		return project.AppLogPath
	case "webhook_secret":
		return project.WebhookSecret
	case "auto_deploy_enabled":
		return project.AutoDeployEnabled
	default:
		return nil
	}
}
