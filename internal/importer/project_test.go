package importer

import (
	"testing"
	"time"

	"github.com/example/portfolio-cli/internal/config"
	"github.com/example/portfolio-cli/internal/domain"
	"github.com/example/portfolio-cli/internal/markdown"
	gitlabremote "github.com/example/portfolio-cli/internal/remote/gitlab"
)

func TestProjectGitLabImporterCreatesAndRefreshesMapping(t *testing.T) {
	cfg := config.Default()
	cfg.Storage.Root = t.TempDir()
	repo := markdown.NewProjectRepository(cfg)
	imp := NewProjectGitLab(repo)

	remote := gitlabremote.Project{
		ID: 42, Name: "Platform API", Path: "api",
		PathWithNamespace: "platform/api",
		Description:       "remote description",
	}
	created, wasCreated, err := imp.ImportRemote("gitlab-main", remote, false)
	if err != nil {
		t.Fatal(err)
	}
	if !wasCreated || created.ID == "" {
		t.Fatalf("created=%#v wasCreated=%v", created, wasCreated)
	}
	if created.GitLab.Remote != "gitlab-main" || created.GitLab.Path != "platform/api" {
		t.Fatalf("mapping=%#v", created.GitLab)
	}

	created.Defaults.Labels = []string{"keep-me"}
	created.Owners = []string{"platform"}
	if err := repo.Save(created); err != nil {
		t.Fatal(err)
	}

	remote.Name = "Platform API v2"
	remote.Description = "updated remotely"
	refreshed, wasCreated, err := imp.ImportRemote("gitlab-main", remote, true)
	if err != nil {
		t.Fatal(err)
	}
	if wasCreated {
		t.Fatal("refresh unexpectedly created a project")
	}
	if refreshed.Name != "Platform API v2" || refreshed.Description != "updated remotely" {
		t.Fatalf("refreshed=%#v", refreshed)
	}
	if len(refreshed.Defaults.Labels) != 1 || refreshed.Defaults.Labels[0] != "keep-me" || len(refreshed.Owners) != 1 {
		t.Fatalf("local defaults/owners were not preserved: %#v", refreshed)
	}
}

func TestProjectGitLabImporterAvoidsLocalIDCollision(t *testing.T) {
	cfg := config.Default()
	cfg.Storage.Root = t.TempDir()
	repo := markdown.NewProjectRepository(cfg)
	now := time.Now().UTC()
	if err := repo.Save(&domain.Project{ID: "api", Name: "Unrelated", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}

	imp := NewProjectGitLab(repo)
	project, created, err := imp.ImportRemote("gitlab-main", gitlabremote.Project{
		ID: 99, Name: "API", Path: "api", PathWithNamespace: "platform/api",
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	if !created {
		t.Fatal("expected a new project")
	}
	if project.ID == "api" {
		t.Fatalf("colliding local ID reused: %#v", project)
	}
}
