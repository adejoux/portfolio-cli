package markdown

import (
	"testing"
	"time"

	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/domain"
)

func TestProjectRepositorySaveFindDelete(t *testing.T) {
	cfg := config.Default()
	cfg.Storage.Root = t.TempDir()
	repo := NewProjectRepository(cfg)
	project := &domain.Project{ID: "platform-api", Name: "Platform API", CreatedAt: time.Now(), UpdatedAt: time.Now()}
	if err := repo.Save(project); err != nil {
		t.Fatal(err)
	}
	found, err := repo.Find("Platform API")
	if err != nil {
		t.Fatal(err)
	}
	if found.ID != project.ID {
		t.Fatalf("got %q", found.ID)
	}
	if _, err := repo.Delete(project.ID); err != nil {
		t.Fatal(err)
	}
}
