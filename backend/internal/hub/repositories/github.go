package repositories

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"github.com/OrcaCD/orca-cd/internal/hub/commitsigning"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/shared/httpclient"
)

const githubAPIBase = "https://api.github.com"

type githubProvider struct{}

type githubBranch struct {
	Name string `json:"name"`
}

type githubTreeResponse struct {
	Tree []struct {
		Path string `json:"path"`
		Type string `json:"type"`
	} `json:"tree"`
}

type githubContentEntry struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

type githubFileResponse struct {
	Content  string `json:"content"`
	Encoding string `json:"encoding"`
}

type githubCommitResponse struct {
	SHA    string `json:"sha"`
	Commit struct {
		Message string `json:"message"`
	} `json:"commit"`
}

type githubGitCommitResponse struct {
	SHA          string `json:"sha"`
	Verification struct {
		Signature *string `json:"signature"`
		Payload   *string `json:"payload"`
	} `json:"verification"`
}

func init() {
	Register(models.GitHub, githubProvider{})
}

// parseGitHubURL validates a GitHub repository URL and returns the owner and repo name.
func parseGitHubURL(rawURL string) (owner, repo string, err error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", "", errors.New("invalid URL")
	}
	if u.Scheme != httpsScheme {
		return "", "", fmt.Errorf("URL must use %s", httpsScheme)
	}
	if u.Host != "github.com" {
		return "", "", errors.New("URL host must be github.com")
	}

	// Also allow URLs ending with .git
	path := strings.TrimPrefix(u.Path, "/")
	path = strings.TrimSuffix(path, ".git")

	parts := strings.SplitN(path, "/", 3)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", errors.New("URL must be in the format https://github.com/{owner}/{repo}")
	}

	owner, repo = parts[0], parts[1]
	if !ownerRe.MatchString(owner) {
		return "", "", errors.New("invalid GitHub owner name")
	}
	if !repoRe.MatchString(repo) {
		return "", "", errors.New("invalid GitHub repository name")
	}

	return owner, repo, nil
}

func (githubProvider) ParseURL(rawURL string) (string, string, error) {
	return parseGitHubURL(rawURL)
}

func (githubProvider) SupportedAuthMethods() []models.RepositoryAuthMethod {
	return []models.RepositoryAuthMethod{
		models.AuthMethodNone,
		models.AuthMethodToken,
	}
}

func (githubProvider) TestConnection(ctx context.Context, repo *models.Repository) error {
	if repo == nil {
		return errors.New("repository is required")
	}

	owner, repoName, err := parseGitHubURL(repo.Url)
	if err != nil {
		return fmt.Errorf("invalid repository URL: %w", err)
	}

	apiURL := fmt.Sprintf("%s/repos/%s/%s", githubAPIBase, owner, repoName)
	req, err := httpclient.NewRequest(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return fmt.Errorf("failed to build GitHub request: %w", err)
	}
	addGitHubHeaders(req, repo)

	resp, err := httpclient.Default.Do(req)
	if err != nil {
		return fmt.Errorf("failed to connect to GitHub: %w", err)
	}
	defer func() {
		err := resp.Body.Close()
		if err != nil {
			fmt.Printf("warning: failed to close GitHub response body: %v\n", err)
		}
	}()

	switch resp.StatusCode {
	case http.StatusOK:
		return nil
	case http.StatusUnauthorized, http.StatusForbidden:
		return errors.New("authentication failed or access denied")
	case http.StatusNotFound:
		return errors.New("repository not found or access denied")
	default:
		return fmt.Errorf("GitHub API returned unexpected status: %d", resp.StatusCode)
	}
}

func (githubProvider) ListBranches(ctx context.Context, repo *models.Repository) ([]string, error) {
	if repo == nil {
		return nil, errors.New("repository is required")
	}

	owner, repoName, err := parseGitHubURL(repo.Url)
	if err != nil {
		return nil, fmt.Errorf("invalid repository URL: %w", err)
	}

	branches := make([]string, 0)

	for page := 1; ; page++ {
		if page > maxProviderPages {
			return nil, errProviderPageLimit
		}

		apiURL := fmt.Sprintf(
			"%s/repos/%s/%s/branches?per_page=%d&page=%d",
			githubAPIBase,
			owner,
			repoName,
			providerPageSize,
			page,
		)
		req, err := httpclient.NewRequest(ctx, http.MethodGet, apiURL, nil)
		if err != nil {
			return nil, fmt.Errorf("failed to build GitHub request: %w", err)
		}
		addGitHubHeaders(req, repo)

		resp, err := httpclient.Default.Do(req)
		if err != nil {
			return nil, fmt.Errorf("failed to fetch GitHub branches: %w", err)
		}

		switch resp.StatusCode {
		case http.StatusOK:
			var parsed []githubBranch
			if err := decodeJSON(resp.Body, &parsed); err != nil {
				closeErr := resp.Body.Close()
				if closeErr != nil {
					fmt.Printf("warning: failed to close GitHub response body: %v\n", closeErr)
				}
				return nil, fmt.Errorf("failed to decode GitHub branches response: %w", err)
			}

			closeErr := resp.Body.Close()
			if closeErr != nil {
				fmt.Printf("warning: failed to close GitHub response body: %v\n", closeErr)
			}

			for _, branch := range parsed {
				if branch.Name != "" {
					branches = append(branches, branch.Name)
				}
			}

			if len(parsed) < providerPageSize {
				sortBranches(branches)
				return branches, nil
			}
		case http.StatusUnauthorized, http.StatusForbidden:
			closeErr := resp.Body.Close()
			if closeErr != nil {
				fmt.Printf("warning: failed to close GitHub response body: %v\n", closeErr)
			}
			return nil, errors.New("authentication failed or access denied")
		case http.StatusNotFound:
			closeErr := resp.Body.Close()
			if closeErr != nil {
				fmt.Printf("warning: failed to close GitHub response body: %v\n", closeErr)
			}
			return nil, errors.New("repository not found or access denied")
		default:
			statusCode := resp.StatusCode
			closeErr := resp.Body.Close()
			if closeErr != nil {
				fmt.Printf("warning: failed to close GitHub response body: %v\n", closeErr)
			}
			return nil, fmt.Errorf("GitHub API returned unexpected status: %d", statusCode)
		}
	}
}

func (githubProvider) ListTree(ctx context.Context, repo *models.Repository, branch string) ([]TreeEntry, error) {
	if repo == nil {
		return nil, errors.New("repository is required")
	}

	if strings.TrimSpace(branch) == "" {
		return nil, errors.New("branch is required")
	}

	owner, repoName, err := parseGitHubURL(repo.Url)
	if err != nil {
		return nil, fmt.Errorf("invalid repository URL: %w", err)
	}

	apiURL := fmt.Sprintf(
		"%s/repos/%s/%s/git/trees/%s?recursive=1",
		githubAPIBase,
		owner,
		repoName,
		url.PathEscape(branch),
	)
	req, err := httpclient.NewRequest(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to build GitHub request: %w", err)
	}
	addGitHubHeaders(req, repo)

	resp, err := httpclient.Default.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch GitHub repository tree: %w", err)
	}
	defer func() {
		err := resp.Body.Close()
		if err != nil {
			fmt.Printf("warning: failed to close GitHub response body: %v\n", err)
		}
	}()

	switch resp.StatusCode {
	case http.StatusOK:
		var parsed githubTreeResponse
		if err := decodeJSON(resp.Body, &parsed); err != nil {
			return nil, fmt.Errorf("failed to decode GitHub tree response: %w", err)
		}

		entries := make([]TreeEntry, 0, len(parsed.Tree))
		for _, entry := range parsed.Tree {
			if entry.Path == "" {
				continue
			}

			switch entry.Type {
			case "blob":
				entries = append(entries, TreeEntry{Path: entry.Path, Type: TreeEntryTypeFile})
			case "tree":
				entries = append(entries, TreeEntry{Path: entry.Path, Type: TreeEntryTypeDir})
			}
		}

		sort.Slice(entries, func(i, j int) bool {
			return entries[i].Path < entries[j].Path
		})

		return entries, nil
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, errors.New("authentication failed or access denied")
	case http.StatusNotFound:
		return nil, errors.New("repository not found or access denied")
	default:
		return nil, fmt.Errorf("GitHub API returned unexpected status: %d", resp.StatusCode)
	}
}

func (githubProvider) ListWorkflowFiles(ctx context.Context, repo *models.Repository) ([]string, error) {
	if repo == nil {
		return nil, errors.New("repository is required")
	}

	owner, repoName, err := parseGitHubURL(repo.Url)
	if err != nil {
		return nil, fmt.Errorf("invalid repository URL: %w", err)
	}

	// Without a ref, GitHub answers for the default branch
	apiURL := fmt.Sprintf("%s/repos/%s/%s/contents/.github/workflows", githubAPIBase, owner, repoName)
	req, err := httpclient.NewRequest(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to build GitHub request: %w", err)
	}
	addGitHubHeaders(req, repo)

	resp, err := httpclient.Default.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch GitHub workflows: %w", err)
	}
	defer func() {
		err := resp.Body.Close()
		if err != nil {
			fmt.Printf("warning: failed to close GitHub response body: %v\n", err)
		}
	}()

	switch resp.StatusCode {
	case http.StatusOK:
		var parsed []githubContentEntry
		if err := decodeJSON(resp.Body, &parsed); err != nil {
			return nil, fmt.Errorf("failed to decode GitHub workflows response: %w", err)
		}

		files := make([]string, 0, len(parsed))
		for _, entry := range parsed {
			name := strings.ToLower(entry.Name)
			if entry.Type == "file" && (strings.HasSuffix(name, ".yml") || strings.HasSuffix(name, ".yaml")) {
				files = append(files, entry.Name)
			}
		}
		sort.Strings(files)
		return files, nil
	case http.StatusNotFound:
		// The repository has no workflows directory
		return []string{}, nil
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, errors.New("authentication failed or access denied")
	default:
		return nil, fmt.Errorf("GitHub API returned unexpected status: %d", resp.StatusCode)
	}
}

func (githubProvider) GetFileContent(ctx context.Context, repo *models.Repository, ref string, path string) (string, error) {
	if repo == nil {
		return "", errors.New("repository is required")
	}

	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", errors.New("ref is required")
	}

	normalizedPath := strings.TrimPrefix(strings.TrimSpace(path), "/")
	if normalizedPath == "" {
		return "", errors.New("path is required")
	}

	owner, repoName, err := parseGitHubURL(repo.Url)
	if err != nil {
		return "", fmt.Errorf("invalid repository URL: %w", err)
	}

	apiURL := fmt.Sprintf(
		"%s/repos/%s/%s/contents/%s?ref=%s",
		githubAPIBase,
		owner,
		repoName,
		url.PathEscape(normalizedPath),
		url.QueryEscape(ref),
	)

	req, err := httpclient.NewRequest(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return "", fmt.Errorf("failed to build GitHub request: %w", err)
	}
	addGitHubHeaders(req, repo)

	resp, err := httpclient.Default.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to fetch GitHub file content: %w", err)
	}
	defer func() {
		err := resp.Body.Close()
		if err != nil {
			fmt.Printf("warning: failed to close GitHub response body: %v\n", err)
		}
	}()

	switch resp.StatusCode {
	case http.StatusOK:
		var parsed githubFileResponse
		if err := decodeJSON(resp.Body, &parsed); err != nil {
			return "", fmt.Errorf("failed to decode GitHub file response: %w", err)
		}

		if !strings.EqualFold(parsed.Encoding, "base64") {
			return "", fmt.Errorf("unsupported GitHub file encoding: %q", parsed.Encoding)
		}

		decoded, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(parsed.Content, "\n", ""))
		if err != nil {
			return "", fmt.Errorf("failed to decode GitHub file content: %w", err)
		}

		return string(decoded), nil
	case http.StatusUnauthorized, http.StatusForbidden:
		return "", errors.New("authentication failed or access denied")
	case http.StatusNotFound:
		return "", errors.New("file not found in repository branch or access denied")
	default:
		return "", fmt.Errorf("GitHub API returned unexpected status: %d", resp.StatusCode)
	}
}

func (githubProvider) GetLatestCommit(ctx context.Context, repo *models.Repository, branch string) (CommitInfo, error) {
	if repo == nil {
		return CommitInfo{}, errors.New("repository is required")
	}

	branch = strings.TrimSpace(branch)
	if branch == "" {
		return CommitInfo{}, errors.New("branch is required")
	}

	owner, repoName, err := parseGitHubURL(repo.Url)
	if err != nil {
		return CommitInfo{}, fmt.Errorf("invalid repository URL: %w", err)
	}

	apiURL := fmt.Sprintf(
		"%s/repos/%s/%s/commits/%s",
		githubAPIBase,
		owner,
		repoName,
		url.PathEscape(branch),
	)

	req, err := httpclient.NewRequest(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return CommitInfo{}, fmt.Errorf("failed to build GitHub request: %w", err)
	}
	addGitHubHeaders(req, repo)

	resp, err := httpclient.Default.Do(req)
	if err != nil {
		return CommitInfo{}, fmt.Errorf("failed to fetch GitHub commit: %w", err)
	}
	defer func() {
		err := resp.Body.Close()
		if err != nil {
			fmt.Printf("warning: failed to close GitHub response body: %v\n", err)
		}
	}()

	switch resp.StatusCode {
	case http.StatusOK:
		var parsed githubCommitResponse
		if err := decodeJSON(resp.Body, &parsed); err != nil {
			return CommitInfo{}, fmt.Errorf("failed to decode GitHub commit response: %w", err)
		}

		if parsed.SHA == "" {
			return CommitInfo{}, errors.New("missing commit hash in GitHub response")
		}

		return CommitInfo{Hash: parsed.SHA, Message: parsed.Commit.Message}, nil
	case http.StatusUnauthorized, http.StatusForbidden:
		return CommitInfo{}, errors.New("authentication failed or access denied")
	case http.StatusNotFound:
		return CommitInfo{}, errors.New("repository or branch not found or access denied")
	default:
		return CommitInfo{}, fmt.Errorf("GitHub API returned unexpected status: %d", resp.StatusCode)
	}
}

func (githubProvider) GetBranchesForCommit(ctx context.Context, repo *models.Repository, sha string) ([]string, error) {
	if repo == nil {
		return nil, errors.New("repository is required")
	}

	sha = strings.TrimSpace(sha)
	if sha == "" {
		return nil, errors.New("sha is required")
	}

	owner, repoName, err := parseGitHubURL(repo.Url)
	if err != nil {
		return nil, fmt.Errorf("invalid repository URL: %w", err)
	}

	apiURL := fmt.Sprintf(
		"%s/repos/%s/%s/commits/%s/branches-where-head",
		githubAPIBase,
		owner,
		repoName,
		url.PathEscape(sha),
	)

	req, err := httpclient.NewRequest(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to build GitHub request: %w", err)
	}
	addGitHubHeaders(req, repo)

	resp, err := httpclient.Default.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch branches for commit: %w", err)
	}
	defer func() {
		err := resp.Body.Close()
		if err != nil {
			fmt.Printf("warning: failed to close GitHub response body: %v\n", err)
		}
	}()

	switch resp.StatusCode {
	case http.StatusOK:
		var parsed []githubBranch
		if err := decodeJSON(resp.Body, &parsed); err != nil {
			return nil, fmt.Errorf("failed to decode GitHub branches-where-head response: %w", err)
		}
		branches := make([]string, 0, len(parsed))
		for _, b := range parsed {
			if b.Name != "" {
				branches = append(branches, b.Name)
			}
		}
		return branches, nil
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, errors.New("authentication failed or access denied")
	case http.StatusNotFound:
		return nil, errors.New("repository or commit not found or access denied")
	default:
		return nil, fmt.Errorf("GitHub API returned unexpected status: %d", resp.StatusCode)
	}
}

func (githubProvider) VerifyCommitSignature(ctx context.Context, repo *models.Repository, sha string, keys *commitsigning.TrustedKeys) (commitsigning.Signer, error) {
	owner, repoName, err := parseGitHubURL(repo.Url)
	if err != nil {
		return commitsigning.Signer{}, fmt.Errorf("invalid repository URL: %w", err)
	}

	apiURL := fmt.Sprintf("%s/repos/%s/%s/git/commits/%s", githubAPIBase, owner, repoName, url.PathEscape(sha))
	req, err := httpclient.NewRequest(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return commitsigning.Signer{}, fmt.Errorf("failed to build GitHub request: %w", err)
	}
	addGitHubHeaders(req, repo)

	var parsed githubGitCommitResponse
	found, err := fetchCommitSignatureJSON(req, "GitHub", &parsed)
	if err != nil {
		return commitsigning.Signer{}, err
	}
	if !found {
		return commitsigning.Signer{}, errors.New("commit not found or access denied")
	}
	return verifyRawCommitSignature(keys, sha, parsed.SHA, parsed.Verification.Signature, parsed.Verification.Payload)
}

func addGitHubHeaders(req *http.Request, repo *models.Repository) {
	req.Header.Set("Accept", "application/vnd.github+json")

	if repo.AuthMethod == models.AuthMethodToken && repo.AuthToken != nil {
		token := strings.TrimSpace(repo.AuthToken.String())
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
	}
}
