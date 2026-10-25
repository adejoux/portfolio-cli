package sync

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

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
	// mu serializes lookups: concurrent writes share the cache, and most
	// lookups are already answered by the preflight before writes start.
	mu     sync.Mutex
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

// labelCacheKey identifies a label lookup. Label names are case-sensitive in
// GitLab ("Backend" and "backend" can be different labels), so the name keeps
// its case; namespace paths do not.
func labelCacheKey(scope, path, name string) string {
	return normalizeCachePart(scope) + "\x00" +
		normalizeCachePart(path) + "\x00" +
		strings.TrimSpace(name)
}

func (c *resolverCache) ResolveLabels(ctx context.Context, scope, path string, names []string) ([]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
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
	c.mu.Lock()
	defer c.mu.Unlock()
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
	c.mu.Lock()
	defer c.mu.Unlock()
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
	c.mu.Lock()
	defer c.mu.Unlock()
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

// labelLookup is one label name to resolve in a GitLab namespace.
type labelLookup struct {
	scope, path, name string
}

// prefetchConcurrency bounds the metadata lookups run at once by Prefetch.
const prefetchConcurrency = 4

// Prefetch resolves labels and users that are not cached yet, several at a
// time. Each label or user is still its own GitLab request, but they no
// longer wait for one another. Results and not-found answers are cached;
// other errors are left for the regular lookups, which report them against
// the item that needs them.
func (c *resolverCache) Prefetch(ctx context.Context, labels []labelLookup, users []string) {
	type job func()
	var jobs []job
	seen := map[string]bool{}

	c.mu.Lock()
	for _, l := range labels {
		key := labelCacheKey(l.scope, l.path, l.name)
		if _, ok := c.labels[key]; ok || seen["label\x00"+key] || c.missing["label\x00"+key] != nil {
			continue
		}
		seen["label\x00"+key] = true
		jobs = append(jobs, func() {
			ids, err := c.client.ResolveLabels(ctx, l.scope, l.path, []string{l.name})
			c.mu.Lock()
			defer c.mu.Unlock()
			if err != nil {
				c.remember("label\x00"+key, err)
				return
			}
			if len(ids) == 1 {
				c.labels[key] = ids[0]
			}
		})
	}
	for _, username := range users {
		key := normalizeCachePart(username)
		if key == "" || seen["user\x00"+key] || c.missing["user\x00"+key] != nil {
			continue
		}
		if _, ok := c.users[key]; ok {
			continue
		}
		seen["user\x00"+key] = true
		jobs = append(jobs, func() {
			ids, err := c.client.ResolveUsers(ctx, []string{username})
			c.mu.Lock()
			defer c.mu.Unlock()
			if err != nil {
				c.remember("user\x00"+key, err)
				return
			}
			if len(ids) == 1 {
				c.users[key] = ids[0]
			}
		})
	}
	c.mu.Unlock()

	slots := make(chan struct{}, prefetchConcurrency)
	var wg sync.WaitGroup
	for _, run := range jobs {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			run()
		}()
	}
	wg.Wait()
}
