package project

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hellodeveye/postdare-go/internal/model"
	"github.com/hellodeveye/postdare-go/internal/notifier"
)

// parseProjectStages reads the deploy_stages a patch carries.
//
// The patch arrives as a generic map, so the pipeline has to be decoded from
// whatever JSON the client sent before it can be checked. A stage that does
// not parse is refused here rather than at deploy time: a pipeline that is
// wrong when it is saved is wrong for every deploy that follows.
func parseProjectStages(value interface{}) ([]model.ProjectStage, error) {
	if value == nil {
		return nil, nil
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("deploy_stages is invalid: %v", err)
	}
	var stages []model.ProjectStage
	if err := json.Unmarshal(raw, &stages); err != nil {
		return nil, fmt.Errorf("deploy_stages must be an array of typed stage objects: %v", err)
	}
	return stages, validateProjectStages(stages)
}

// validateProjectStages refuses a pipeline that could not run.
//
// A stage is checked against its own type: a command stage needs a command, a
// health check needs a URL, an outbound webhook needs a URL and a template it
// actually knows. A stage that is switched off is not checked that way --
// disabled means "not run", so it does not have to be runnable.
func validateProjectStages(stages []model.ProjectStage) error {
	for i, st := range stages {
		if strings.TrimSpace(st.Name) == "" {
			return fmt.Errorf("deploy_stages[%d].name is required", i)
		}
		switch st.Type {
		case model.ProjectStageTypeCommand:
			var cfg model.CommandStageConfig
			if err := parseStageConfig(st, &cfg); err != nil {
				return fmt.Errorf("deploy_stages[%d].config is invalid: %v", i, err)
			}
			if st.Enabled && strings.TrimSpace(cfg.Command) == "" {
				return fmt.Errorf("deploy_stages[%d].config.command is required", i)
			}
			if cfg.CaptureAs != "" && model.NormalizeReportType(cfg.CaptureAs) == "" {
				return fmt.Errorf("deploy_stages[%d].config.capture_as must be one of %s", i, strings.Join(model.ReportTypes(), ", "))
			}
		case model.ProjectStageTypeHealthCheck:
			var cfg model.HealthCheckStageConfig
			if err := parseStageConfig(st, &cfg); err != nil {
				return fmt.Errorf("deploy_stages[%d].config is invalid: %v", i, err)
			}
			if st.Enabled && strings.TrimSpace(cfg.URL) == "" {
				return fmt.Errorf("deploy_stages[%d].config.url is required", i)
			}
		case model.ProjectStageTypeOutboundWebhook:
			var cfg model.OutboundWebhookStageConfig
			if err := parseStageConfig(st, &cfg); err != nil {
				return fmt.Errorf("deploy_stages[%d].config is invalid: %v", i, err)
			}
			if st.Enabled && strings.TrimSpace(cfg.URL) == "" {
				return fmt.Errorf("deploy_stages[%d].config.url is required", i)
			}
			if cfg.Template != "" && !notifier.IsTemplate(cfg.Template) {
				return fmt.Errorf("deploy_stages[%d].config.template is unsupported", i)
			}
		default:
			return fmt.Errorf("deploy_stages[%d].type must be command, health_check or outbound_webhook", i)
		}
		switch st.RunWhen {
		case "", model.ProjectStageRunWhenSuccess, model.ProjectStageRunWhenFailed, model.ProjectStageRunWhenAlways:
		default:
			return fmt.Errorf("deploy_stages[%d].run_when must be success, failed or always", i)
		}
	}
	return nil
}

// parseStageConfig decodes a stage's config into the shape its type calls for.
func parseStageConfig(stage model.ProjectStage, out interface{}) error {
	if len(stage.Config) == 0 {
		return nil
	}
	return json.Unmarshal(stage.Config, out)
}

// outboundWebhookConfig reads an outbound webhook stage's configuration.
func outboundWebhookConfig(stage model.ProjectStage) (model.OutboundWebhookStageConfig, bool) {
	var cfg model.OutboundWebhookStageConfig
	if err := parseStageConfig(stage, &cfg); err != nil {
		return cfg, false
	}
	return cfg, true
}
