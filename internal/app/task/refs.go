package task

import (
	"context"
	"strings"

	"github.com/hellodeveye/postdare-go/internal/gitclient"
	"github.com/hellodeveye/postdare-go/internal/model"
)

// ListProjectRefs lists a project's branches or tags through its provider API.
//
// The project must name the repository it deploys (RepoURL); without one there
// is nothing to read, and answering an empty list would hide a misconfigured
// project rather than surface it.
func (s *TaskService) ListProjectRefs(ctx context.Context, project model.Project, refType gitclient.RefType) ([]string, error) {
	if strings.TrimSpace(project.RepoURL) == "" {
		return nil, ErrRepoURLNotConfigured
	}
	if refType != gitclient.RefBranch && refType != gitclient.RefTag {
		return nil, ErrInvalidRefType
	}
	return s.GitClient.ListRefs(ctx, project.GitProvider, project.RepoURL, refType)
}
