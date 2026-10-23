package sync

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/adejoux/portfolio-cli/internal/domain"
	gitlabremote "github.com/adejoux/portfolio-cli/internal/remote/gitlab"
)

type gitLabResolver interface {
	ResolveLabels(context.Context, string, string, []string) ([]string, error)
	ResolveUsers(context.Context, []string) ([]string, error)
	ResolveStatus(context.Context, string) (string, error)
	WorkItemTypeID(context.Context, string, domain.Kind) (string, error)
}

// resolverCache is intentionally scoped to one sync apply. It eliminates
// repeated metadata lookups without carrying stale GitLab metadata between
// synchronization runs.
type resolverCache struct {
	client gitLabResolver

	labels map[string]string
	users  map[string]string
	status map[string]string
	types  map[string]string

	// missing remembers lookups GitLab answered with "not found", so a label
	// or user that does not exist is looked up once per run, not once per
	// work item that refers to it.
	missing map[string]error
}

func newResolverCache(client gitLabResolver) *resolverCache {
	return &resolverCache{
		client: client,
		labels: map[string]string{},
		users:  map[string]string{},
		status: map[string]string{},
		types:  map[string]string{},

		missing: map[string]error{},
	}
}

// remember caches a not-found answer under key and returns err unchanged.
func (c *resolverCache) remember(key string, err error) error {
	var notFound *gitlabremote.NotFoundError
	if errors.As(err, &notFound) {
		c.missing[key] = err
	}
	return err
}

func normalizeCachePart(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

func labelCacheKey(scope, path, name string) string {
	return normalizeCachePart(scope) + "\x00" +
		normalizeCachePart(path) + "\x00" +
		normalizeCachePart(name)
}

func (c *resolverCache) ResolveLabels(ctx context.Context, scope, path string, names []string) ([]string, error) {
	if len(names) == 0 {
		return nil, nil
	}

	missingNames := make([]string, 0)
	missingKeys := make([]string, 0)
	seenMissing := map[string]bool{}

	for _, name := range names {
		key := labelCacheKey(scope, path, name)
		if err, ok := c.missing["label\x00"+key]; ok {
			return nil, err
		}
		if _, ok := c.labels[key]; ok || seenMissing[key] {
			continue
		}
		seenMissing[key] = true
		missingNames = append(missingNames, name)
		missingKeys = append(missingKeys, key)
	}

	if len(missingNames) > 0 {
		ids, err := c.client.ResolveLabels(ctx, scope, path, missingNames)
		if err != nil {
			var notFound *gitlabremote.NotFoundError
			if errors.As(err, &notFound) {
				c.remember("label\x00"+labelCacheKey(scope, path, notFound.Name), err)
			}
			return nil, err
		}
		if len(ids) != len(missingNames) {
			return nil, fmt.Errorf("GitLab label resolver returned %d IDs for %d labels", len(ids), len(missingNames))
		}
		for i, id := range ids {
			c.labels[missingKeys[i]] = id
		}
	}

	out := make([]string, 0, len(names))
	for _, name := range names {
		id, ok := c.labels[labelCacheKey(scope, path, name)]
		if !ok {
			return nil, fmt.Errorf("label %q was not resolved for %s %q", name, scope, path)
		}
		out = append(out, id)
	}
	return out, nil
}

func (c *resolverCache) ResolveUsers(ctx context.Context, usernames []string) ([]string, error) {
	if len(usernames) == 0 {
		return nil, nil
	}

	// Resolve each missing username once. ResolveUsers itself de-duplicates, but
	// individual caching lets different assignee combinations share results.
	for _, username := range usernames {
		key := normalizeCachePart(username)
		if key == "" {
			continue
		}
		if _, ok := c.users[key]; ok {
			continue
		}
		if err, ok := c.missing["user\x00"+key]; ok {
			return nil, err
		}
		ids, err := c.client.ResolveUsers(ctx, []string{username})
		if err != nil {
			return nil, c.remember("user\x00"+key, err)
		}
		if len(ids) != 1 {
			return nil, fmt.Errorf("GitLab user resolver returned %d IDs for user %q", len(ids), username)
		}
		c.users[key] = ids[0]
	}

	out := make([]string, 0, len(usernames))
	seen := map[string]bool{}
	for _, username := range usernames {
		key := normalizeCachePart(username)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		id, ok := c.users[key]
		if !ok {
			return nil, fmt.Errorf("user %q was not resolved", username)
		}
		out = append(out, id)
	}
	return out, nil
}

func (c *resolverCache) ResolveStatus(ctx context.Context, name string) (string, error) {
	key := normalizeCachePart(name)
	if key == "" {
		return "", nil
	}
	if id, ok := c.status[key]; ok {
		return id, nil
	}
	if err, ok := c.missing["status\x00"+key]; ok {
		return "", err
	}
	id, err := c.client.ResolveStatus(ctx, name)
	if err != nil {
		return "", c.remember("status\x00"+key, err)
	}
	c.status[key] = id
	return id, nil
}

func (c *resolverCache) WorkItemTypeID(ctx context.Context, namespacePath string, kind domain.Kind) (string, error) {
	key := normalizeCachePart(namespacePath) + "\x00" + normalizeCachePart(string(kind))
	if id, ok := c.types[key]; ok {
		return id, nil
	}
	id, err := c.client.WorkItemTypeID(ctx, namespacePath, kind)
	if err != nil {
		return "", err
	}
	c.types[key] = id
	return id, nil
}

var _ gitLabResolver = (*gitlabremote.Client)(nil)
