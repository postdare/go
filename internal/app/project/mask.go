package project

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hellodeveye/postdare-go/internal/model"
	"github.com/hellodeveye/postdare-go/internal/util"
)

// MaskProjects masks a list of projects for the wire.
func MaskProjects(projects []model.Project) []model.Project {
	out := make([]model.Project, len(projects))
	for i, project := range projects {
		out[i] = MaskProject(project)
	}
	return out
}

// MaskTasks masks the project each deploy task carries.
//
// A task holds no secret of its own; the project it belongs to does, and a
// list of deploys is not a reason to hand that secret out. So the rule is the
// project's rule, and it is applied here: every way a project reaches the
// wire -- on its own, or inside a task -- is masked by this package.
func MaskTasks(tasks []model.DeployTask) []model.DeployTask {
	out := make([]model.DeployTask, len(tasks))
	for i, task := range tasks {
		out[i] = MaskTask(task)
	}
	return out
}

// MaskTask masks the project a deploy task carries.
//
// A task that carries no project is left alone: there is nothing to mask.
func MaskTask(task model.DeployTask) model.DeployTask {
	if task.Project != nil {
		masked := MaskProject(*task.Project)
		task.Project = &masked
	}
	return task
}

// MaskProject masks the secrets a project holds.
//
// The webhook secret and the outbound webhook stage's URL are both things
// that would let somebody talk to the server or to a third party on its
// behalf, so a read of a project does not hand them over. The masking keeps
// enough of each value to recognize it -- which one it is -- and nothing
// more.
func MaskProject(project model.Project) model.Project {
	project.WebhookSecret = util.MaskSecret(project.WebhookSecret)
	for i, stage := range project.Stages {
		if stage.Type != model.ProjectStageTypeOutboundWebhook {
			continue
		}
		var cfg model.OutboundWebhookStageConfig
		if err := parseStageConfig(stage, &cfg); err != nil {
			continue
		}
		if strings.TrimSpace(cfg.URL) == "" {
			continue
		}
		cfg.URL = util.MaskSecret(cfg.URL)
		raw, err := json.Marshal(cfg)
		if err != nil {
			continue
		}
		project.Stages[i].Config = raw
	}
	return project
}

// preserveMaskedOutboundWebhookURLs puts the real URL back into a stage that
// was patched with the masked one.
//
// A client that reads a project sees the masked URL, so a patch that sends
// the project back unchanged sends the masked URL with it. Writing that
// masked URL down would destroy the real one, so the stage that matches the
// old one keeps the old URL.
func preserveMaskedOutboundWebhookURLs(existing []model.ProjectStage, next []model.ProjectStage) error {
	used := map[int]bool{}
	for i := range next {
		if next[i].Type != model.ProjectStageTypeOutboundWebhook {
			continue
		}
		var cfg model.OutboundWebhookStageConfig
		if err := parseStageConfig(next[i], &cfg); err != nil {
			return fmt.Errorf("deploy_stages[%d].config is invalid: %v", i, err)
		}
		if !strings.Contains(cfg.URL, "******") {
			continue
		}
		oldCfg, ok := findExistingOutboundWebhookConfig(existing, next[i], i, used)
		if !ok || strings.TrimSpace(oldCfg.URL) == "" {
			continue
		}
		cfg.URL = oldCfg.URL
		raw, err := json.Marshal(cfg)
		if err != nil {
			return fmt.Errorf("deploy_stages[%d].config is invalid: %v", i, err)
		}
		next[i].Config = raw
	}
	return nil
}

// findExistingOutboundWebhookConfig finds the old stage that a patched one
// replaces.
//
// The stage is matched by name first, and by position second: a client that
// renamed the stage is sending a different stage, but a client that kept the
// names and reordered them is sending the same stages.
func findExistingOutboundWebhookConfig(stages []model.ProjectStage, target model.ProjectStage, index int, used map[int]bool) (model.OutboundWebhookStageConfig, bool) {
	for i, stage := range stages {
		if used[i] || stage.Type != model.ProjectStageTypeOutboundWebhook || stage.Name != target.Name {
			continue
		}
		cfg, ok := outboundWebhookConfig(stage)
		if ok {
			used[i] = true
			return cfg, true
		}
	}
	if index >= 0 && index < len(stages) && !used[index] {
		stage := stages[index]
		if stage.Type == model.ProjectStageTypeOutboundWebhook {
			cfg, ok := outboundWebhookConfig(stage)
			if ok {
				used[index] = true
				return cfg, true
			}
		}
	}
	return model.OutboundWebhookStageConfig{}, false
}

// isMaskedValue reports whether a value is a masked placeholder rather than a
// real secret.
//
// A client that patches a project it just read sends the masked value back.
// Treating that as a new secret would replace the real one with the mask, so
// a masked value is recognised and left alone.
func isMaskedValue(value interface{}) bool {
	s, ok := value.(string)
	return ok && strings.Contains(s, "******")
}
