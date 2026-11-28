package project

import (
	"context"

	"github.com/hellodeveye/postdare-go/internal/model"
	"github.com/hellodeveye/postdare-go/internal/util"
)

// projectSortFields are the columns a project list may be ordered by.
//
// The list is closed on purpose: the sort arrives as a string from the query,
// and a column that is not on this list would put whatever the client wrote
// into an ORDER BY.
var projectSortFields = map[string]bool{
	"created_at": true, "updated_at": true, "name": true,
}

// ProjectFilter narrows a list of projects.
type ProjectFilter struct {
	// Provider keeps only the projects served by one git provider.
	Provider string
	// Sort is the raw sort expression the client asked for.
	Sort string
	// Limit and Offset are the page the client asked for.
	Limit  int
	Offset int
}

// ListProjects returns the projects on one page, and how many there are in
// all.
//
// The count is taken from the same filter as the page, so the total a client
// paginates against is the total of the list it is looking at.
func (s *ProjectService) ListProjects(ctx context.Context, filter ProjectFilter) ([]model.Project, int64, error) {
	query := s.DB.WithContext(ctx).Model(&model.Project{})
	if filter.Provider != "" {
		query = query.Where("git_provider = ?", filter.Provider)
	}
	var total int64
	_ = query.Count(&total).Error
	var projects []model.Project
	sortClause := util.SortClause(filter.Sort, projectSortFields, "created_at desc")
	if err := query.Order(sortClause).Limit(filter.Limit).Offset(filter.Offset).Find(&projects).Error; err != nil {
		return nil, 0, err
	}
	return projects, total, nil
}

// LoadProject reads one project.
//
// A project that is not there answers ErrProjectNotFound.
func (s *ProjectService) LoadProject(ctx context.Context, id uint64) (*model.Project, error) {
	var project model.Project
	if err := s.DB.WithContext(ctx).First(&project, id).Error; err != nil {
		return nil, ErrProjectNotFound
	}
	return &project, nil
}

// CreateProject files a new project.
//
// The defaults are filled in before the project is checked, so a client that
// names no provider and no branch gets the ones the server deploys with. A
// project key that is already in use is refused by the unique index rather
// than by a check of its own.
func (s *ProjectService) CreateProject(ctx context.Context, project *model.Project) error {
	if project.GitProvider == "" {
		project.GitProvider = model.GitProviderGitee
	}
	if project.Branch == "" {
		project.Branch = "main"
	}
	if err := validateProject(*project); err != nil {
		return invalidProject(err)
	}
	return s.DB.WithContext(ctx).Create(project).Error
}

// UpdateProject applies a patch to a project.
//
// The patch names the fields it changes, and only the fields a project
// exposes may be changed. The project is checked whole before anything is
// written, so a patch that would leave the project undeployable is refused
// rather than half applied.
//
// The pipeline is written on its own, through Select, so that emptying it
// persists as an empty list instead of being read as "no change".
func (s *ProjectService) UpdateProject(ctx context.Context, project *model.Project, payload map[string]interface{}) (*model.Project, error) {
	updates := map[string]interface{}{}
	stagesChanged := false
	for key, value := range payload {
		if !projectFieldAllowed(key) {
			continue
		}
		if key == "webhook_secret" && isMaskedValue(value) {
			continue
		}
		if err := applyProjectUpdate(project, key, value); err != nil {
			return nil, invalidProject(err)
		}
		// deploy_stages is a JSON serializer field; it is persisted separately
		// below so gorm runs the serializer (map-based Updates would not).
		if key == "deploy_stages" {
			stagesChanged = true
			continue
		}
		updates[key] = projectUpdateValue(*project, key)
	}
	if len(updates) == 0 && !stagesChanged {
		return project, nil
	}
	if err := validateProject(*project); err != nil {
		return nil, invalidProject(err)
	}
	if len(updates) > 0 {
		if err := s.DB.WithContext(ctx).Model(project).Updates(updates).Error; err != nil {
			return nil, err
		}
	}
	if stagesChanged {
		// Select forces the field to be written even when the pipeline is emptied.
		if err := s.DB.WithContext(ctx).Model(project).Select("Stages").Updates(*project).Error; err != nil {
			return nil, err
		}
	}
	_ = s.DB.WithContext(ctx).First(project, project.ID).Error
	return project, nil
}
