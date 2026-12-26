// Package gitclient lists branches and tags of a git repository through the
// Gitee or GitHub API. It is used by the deploy run dialog to offer the branch
// a manual deploy should target. Tokens are optional for public repositories;
// a private repository requires the token configured for its provider.
package gitclient

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/hellodeveye/postdare-go/internal/config"
	"github.com/hellodeveye/postdare-go/internal/model"
)

const (
	// giteeDefaultBase is the public Gitee host. Gitee keeps its API under
	// /api/v5 relative to the host.
	giteeDefaultBase = "https://gitee.com"
	// githubDefaultBase is the public GitHub API host.
	githubDefaultBase = "https://api.github.com"
	// pageSize is the per-page count for the paginated ref list endpoints.
	pageSize = 100
)

// Client lists git refs through the configured provider credentials.
type Client struct {
	providers config.GitProvidersConfig
	http      *http.Client
}

// New builds a Client from the git_providers config block.
func New(providers config.GitProvidersConfig) *Client {
	return &Client{
		providers: providers,
		http:      &http.Client{Timeout: 20 * time.Second},
	}
}

// RefType distinguishes branches from tags when listing refs.
type RefType string

const (
	RefBranch RefType = "branch"
	RefTag    RefType = "tag"
)

// ListRefs returns the names of the given ref type for a repository.
// repoURL is the project's configured repository address; provider names the
// git host. The returned slice is in the order the host returned them.
func (c *Client) ListRefs(ctx context.Context, provider, repoURL string, refType RefType) ([]string, error) {
	owner, repo, err := ParseRepoPath(repoURL)
	if err != nil {
		return nil, err
	}
	switch provider {
	case model.GitProviderGitee:
		return c.listGitee(ctx, owner, repo, refType)
	case model.GitProviderGitHub:
		return c.listGitHub(ctx, owner, repo, refType)
	default:
		return nil, fmt.Errorf("unsupported git provider %q", provider)
	}
}

func (c *Client) listGitee(ctx context.Context, owner, repo string, refType RefType) ([]string, error) {
	base := strings.TrimRight(c.providers.Gitee.BaseURL, "/")
	if base == "" {
		base = giteeDefaultBase
	}
	endpoint := base + "/api/v5/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(repo)
	return c.listRefs(ctx, endpoint, refType, func(q url.Values, _ http.Header) {
		if token := strings.TrimSpace(c.providers.Gitee.APIToken); token != "" {
			q.Set("access_token", token)
		}
	})
}

func (c *Client) listGitHub(ctx context.Context, owner, repo string, refType RefType) ([]string, error) {
	base := strings.TrimRight(c.providers.GitHub.BaseURL, "/")
	if base == "" {
		base = githubDefaultBase
	}
	endpoint := base + "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(repo)
	return c.listRefs(ctx, endpoint, refType, func(_ url.Values, h http.Header) {
		if token := strings.TrimSpace(c.providers.GitHub.APIToken); token != "" {
			h.Set("Authorization", "Bearer "+token)
		}
	})
}

// listRefs walks the paginated ref endpoint of one provider and returns the
// names it saw. withAuth fills the per-request query/header the provider's
// credential scheme needs (Gitee: access_token query; GitHub: Bearer header).
func (c *Client) listRefs(ctx context.Context, endpoint string, refType RefType, withAuth func(url.Values, http.Header)) ([]string, error) {
	refs, err := refPath(refType)
	if err != nil {
		return nil, err
	}
	endpoint = endpoint + "/" + refs
	var names []string
	for page := 1; ; page++ {
		q := url.Values{}
		q.Set("per_page", fmt.Sprintf("%d", pageSize))
		q.Set("page", fmt.Sprintf("%d", page))
		header := http.Header{}
		if withAuth != nil {
			withAuth(q, header)
		}
		var batch []struct {
			Name string `json:"name"`
		}
		if err := c.getJSON(ctx, endpoint+"?"+q.Encode(), header, &batch); err != nil {
			return nil, err
		}
		for _, ref := range batch {
			if name := strings.TrimSpace(ref.Name); name != "" {
				names = append(names, name)
			}
		}
		if len(batch) < pageSize {
			break
		}
	}
	return names, nil
}

func (c *Client) getJSON(ctx context.Context, endpoint string, header http.Header, out interface{}) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return fmt.Errorf("build ref request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	for key, values := range header {
		for _, value := range values {
			req.Header.Set(key, value)
		}
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("list refs: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("list refs failed with status %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("decode refs response: %w", err)
	}
	return nil
}

// refPath maps a RefType to the API path segment the provider uses.
func refPath(refType RefType) (string, error) {
	switch refType {
	case RefBranch:
		return "branches", nil
	case RefTag:
		return "tags", nil
	default:
		return "", fmt.Errorf("unsupported ref type %q", refType)
	}
}

// ParseRepoPath extracts the owner and repository name from a repository URL.
// It accepts the common forms: https://host/owner/repo(.git), ssh://git@host/owner/repo.git
// and the scp-like git@host:owner/repo.git.
func ParseRepoPath(repoURL string) (string, string, error) {
	raw := strings.TrimSpace(repoURL)
	if raw == "" {
		return "", "", fmt.Errorf("repository url is empty")
	}
	// A scp-like URL separates the host from the path with ':', not '/', and has
	// no scheme. Track that before we strip anything.
	scpLike := !strings.Contains(raw, "://") && strings.Contains(raw, ":")
	raw = strings.TrimSuffix(raw, ".git")
	raw = strings.Trim(raw, "/")
	if idx := strings.Index(raw, "://"); idx >= 0 {
		raw = raw[idx+3:]
	}
	if at := strings.Index(raw, "@"); at >= 0 {
		raw = raw[at+1:]
	}
	if scpLike {
		if idx := strings.Index(raw, ":"); idx >= 0 {
			raw = raw[idx+1:]
		}
	} else {
		if idx := strings.Index(raw, "/"); idx >= 0 {
			raw = raw[idx+1:]
		}
	}
	parts := strings.Split(raw, "/")
	if len(parts) < 2 {
		return "", "", fmt.Errorf("repository url %q does not name an owner and repo", repoURL)
	}
	owner := strings.TrimSpace(parts[len(parts)-2])
	repo := strings.TrimSpace(parts[len(parts)-1])
	if owner == "" || repo == "" {
		return "", "", fmt.Errorf("repository url %q does not name an owner and repo", repoURL)
	}
	return owner, repo, nil
}
