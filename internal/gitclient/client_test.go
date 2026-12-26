package gitclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hellodeveye/postdare-go/internal/config"
	"github.com/hellodeveye/postdare-go/internal/model"
)

func TestParseRepoPath(t *testing.T) {
	cases := []struct {
		url       string
		owner     string
		repo      string
		wantError bool
	}{
		{url: "https://gitee.com/owner/repo", owner: "owner", repo: "repo"},
		{url: "https://gitee.com/owner/repo.git", owner: "owner", repo: "repo"},
		{url: "https://github.com/owner/repo.git", owner: "owner", repo: "repo"},
		{url: "https://github.com/owner/group/repo.git", owner: "group", repo: "repo"},
		{url: "git@gitee.com:owner/repo.git", owner: "owner", repo: "repo"},
		{url: "ssh://git@github.com/owner/repo.git", owner: "owner", repo: "repo"},
		{url: "https://gitee.com/repo", wantError: true},
		{url: "", wantError: true},
	}
	for _, tc := range cases {
		owner, repo, err := ParseRepoPath(tc.url)
		if tc.wantError {
			if err == nil {
				t.Fatalf("ParseRepoPath(%q) expected error, got %q/%q", tc.url, owner, repo)
			}
			continue
		}
		if err != nil {
			t.Fatalf("ParseRepoPath(%q) error: %v", tc.url, err)
		}
		if owner != tc.owner || repo != tc.repo {
			t.Fatalf("ParseRepoPath(%q) = %q/%q, want %q/%q", tc.url, owner, repo, tc.owner, tc.repo)
		}
	}
}

func TestListGiteeBranches(t *testing.T) {
	var gotToken string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotToken = r.URL.Query().Get("access_token")
		if r.URL.Path != "/api/v5/repos/owner/repo/branches" {
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"name":"main"},{"name":"develop"},{"name":"feat/xxx"}]`))
	}))
	defer server.Close()

	client := New(config.GitProvidersConfig{Gitee: config.GitProviderConfig{APIToken: "gitee-token", BaseURL: server.URL}})
	refs, err := client.ListRefs(context.Background(), model.GitProviderGitee, "https://gitee.com/owner/repo", RefBranch)
	if err != nil {
		t.Fatalf("ListRefs error: %v", err)
	}
	if gotToken != "gitee-token" {
		t.Fatalf("expected access_token=gitee-token, got %q", gotToken)
	}
	if len(refs) != 3 || refs[0] != "main" || refs[1] != "develop" || refs[2] != "feat/xxx" {
		t.Fatalf("unexpected refs %v", refs)
	}
}

func TestListGitHubBranches(t *testing.T) {
	var gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		if r.URL.Path != "/repos/owner/repo/branches" {
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"name":"main"},{"name":"release"}]`))
	}))
	defer server.Close()

	client := New(config.GitProvidersConfig{GitHub: config.GitProviderConfig{APIToken: "github-token", BaseURL: server.URL}})
	refs, err := client.ListRefs(context.Background(), model.GitProviderGitHub, "https://github.com/owner/repo", RefBranch)
	if err != nil {
		t.Fatalf("ListRefs error: %v", err)
	}
	if gotAuth != "Bearer github-token" {
		t.Fatalf("expected Authorization Bearer github-token, got %q", gotAuth)
	}
	if len(refs) != 2 || refs[0] != "main" || refs[1] != "release" {
		t.Fatalf("unexpected refs %v", refs)
	}
}

func TestListGiteeTags(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v5/repos/owner/repo/tags" {
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"name":"v1.0.0"},{"name":"v1.1.0"}]`))
	}))
	defer server.Close()

	client := New(config.GitProvidersConfig{Gitee: config.GitProviderConfig{BaseURL: server.URL}})
	refs, err := client.ListRefs(context.Background(), model.GitProviderGitee, "https://gitee.com/owner/repo", RefTag)
	if err != nil {
		t.Fatalf("ListRefs error: %v", err)
	}
	if len(refs) != 2 || refs[0] != "v1.0.0" || refs[1] != "v1.1.0" {
		t.Fatalf("unexpected refs %v", refs)
	}
}

func TestListRefsPagination(t *testing.T) {
	var pages int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pages++
		page := r.URL.Query().Get("page")
		w.Header().Set("Content-Type", "application/json")
		if page == "1" {
			// A full page of pageSize refs forces the client to request page 2.
			full := make([]map[string]string, 0, pageSize)
			for i := 0; i < pageSize; i++ {
				full = append(full, map[string]string{"name": "branch-" + string(rune('a'+i%26)) + string(rune('0'+i/26))})
			}
			raw, _ := json.Marshal(full)
			_, _ = w.Write(raw)
			return
		}
		_, _ = w.Write([]byte(`[{"name":"tail"}]`))
	}))
	defer server.Close()

	client := New(config.GitProvidersConfig{Gitee: config.GitProviderConfig{BaseURL: server.URL}})
	refs, err := client.ListRefs(context.Background(), model.GitProviderGitee, "https://gitee.com/owner/repo", RefBranch)
	if err != nil {
		t.Fatalf("ListRefs error: %v", err)
	}
	if pages != 2 {
		t.Fatalf("expected 2 pages, got %d", pages)
	}
	if len(refs) != pageSize+1 {
		t.Fatalf("expected %d refs, got %d", pageSize+1, len(refs))
	}
	if refs[len(refs)-1] != "tail" {
		t.Fatalf("expected last ref tail, got %q", refs[len(refs)-1])
	}
}

func TestListRefsEmptyURL(t *testing.T) {
	client := New(config.GitProvidersConfig{})
	if _, err := client.ListRefs(context.Background(), model.GitProviderGitee, "", RefBranch); err == nil {
		t.Fatal("expected error for empty repo url")
	}
}

func TestListRefsUnsupportedProvider(t *testing.T) {
	client := New(config.GitProvidersConfig{})
	if _, err := client.ListRefs(context.Background(), "gitlab", "https://gitlab.com/owner/repo", RefBranch); err == nil {
		t.Fatal("expected error for unsupported provider")
	}
}
