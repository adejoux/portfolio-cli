package sync

import (
	gitlabremote "github.com/adejoux/portfolio-cli/internal/remote/gitlab"
	"github.com/adejoux/portfolio-cli/internal/usercache"
)

func cacheRemoteUsers(root, remoteName string, items map[string]gitlabremote.WorkItem) error {
	if len(items) == 0 {
		return nil
	}
	users := make([]usercache.User, 0)
	for _, item := range items {
		for _, assignee := range item.AssigneeDetails {
			users = append(users, usercache.User{Username: assignee.Username, Name: assignee.Name})
		}
	}
	if len(users) == 0 {
		return nil
	}
	return usercache.NewStore(root).Upsert(remoteName, users)
}
