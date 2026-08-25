package server

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	gitlabremote "github.com/example/portfolio-cli/internal/remote/gitlab"
	"github.com/example/portfolio-cli/internal/service"
	"github.com/example/portfolio-cli/internal/usercache"
)

const assigneeNameTTL = 24 * time.Hour

func (s *Server) refreshAssigneeNames(ctx context.Context, snap service.Snapshot) (bool, error) {
	if s.userCache == nil || strings.TrimSpace(snap.Remote) == "" {
		return false, nil
	}
	remoteCfg, ok := s.cfg.Remotes[snap.Remote]
	if !ok || remoteCfg.Type != "gitlab" {
		return false, nil
	}

	cutoff := time.Now().UTC().Add(-assigneeNameTTL)
	wanted := map[string]string{}
	collect := func(usernames []string) {
		for _, username := range usernames {
			username = strings.TrimSpace(username)
			key := strings.ToLower(username)
			if key == "" {
				continue
			}
			if cached, ok := snap.Users[key]; ok && strings.TrimSpace(cached.Name) != "" && cached.FetchedAt.After(cutoff) {
				continue
			}
			wanted[key] = username
		}
	}
	for _, item := range snap.Epics {
		collect(item.Assignees)
	}
	for _, item := range snap.Issues {
		collect(item.Assignees)
	}
	for _, project := range snap.Projects {
		if project == nil {
			continue
		}
		collect(project.Defaults.Assignees)
		collect(project.Owners)
	}
	if len(wanted) == 0 {
		return false, nil
	}

	usernames := make([]string, 0, len(wanted))
	for _, username := range wanted {
		usernames = append(usernames, username)
	}
	sort.Slice(usernames, func(i, j int) bool { return strings.ToLower(usernames[i]) < strings.ToLower(usernames[j]) })

	client, err := gitlabremote.New(remoteCfg)
	if err != nil {
		return false, err
	}
	resolved, err := client.LookupUsers(ctx, usernames)
	if err != nil {
		return false, fmt.Errorf("resolve GitLab assignee names: %w", err)
	}
	if len(resolved) == 0 {
		return false, nil
	}
	users := make([]usercache.User, 0, len(resolved))
	now := time.Now().UTC()
	for _, user := range resolved {
		users = append(users, usercache.User{Username: user.Username, Name: user.Name, FetchedAt: now})
	}
	if err := s.userCache.Upsert(snap.Remote, users); err != nil {
		return false, fmt.Errorf("persist GitLab assignee names: %w", err)
	}
	return true, nil
}
