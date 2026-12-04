package releasenotes

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/markdown"
)

// Markers delimit the published customer notes in a milestone description.
const (
	PublishStart = "<!-- release-notes:start -->"
	PublishEnd   = "<!-- release-notes:end -->"
)

// PublishedDescription returns description with notes between the markers:
// the block is replaced when present and appended otherwise, so the rest of
// the description is kept as written.
func PublishedDescription(description, notes string) string {
	block := PublishStart + "\n" + strings.TrimSpace(notes) + "\n" + PublishEnd
	start := strings.Index(description, PublishStart)
	end := strings.Index(description, PublishEnd)
	if start >= 0 && end > start {
		return description[:start] + block + description[end+len(PublishEnd):]
	}
	description = strings.TrimRight(description, "\n")
	if strings.TrimSpace(description) == "" {
		return block + "\n"
	}
	return description + "\n\n" + block + "\n"
}

// publishableNotes drops what only makes sense in the file: the generation
// comment and the title, which the milestone already shows.
func publishableNotes(content string) string {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	for len(lines) > 0 {
		line := strings.TrimSpace(lines[0])
		if line == "" || (strings.HasPrefix(line, "<!--") && strings.HasSuffix(line, "-->")) || strings.HasPrefix(line, "# ") {
			lines = lines[1:]
			continue
		}
		break
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// Publish copies the saved customer notes of a milestone into its
// description, between the markers. The next sync pushes the description to
// GitLab like any other edit.
func Publish(cfg config.Config, milestoneRef string) (string, error) {
	repo := markdown.NewMilestoneRepository(cfg)
	milestone, err := repo.Find(milestoneRef)
	if err != nil {
		return "", err
	}
	path := Path(cfg, milestone, AudienceCustomers)
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("no customer release notes to publish: write %s first", path)
		}
		return "", err
	}
	notes := publishableNotes(string(raw))
	if notes == "" {
		return "", fmt.Errorf("%s is empty", path)
	}
	description := PublishedDescription(milestone.Description, notes)
	if description == milestone.Description {
		return path, nil
	}
	milestone.Description = description
	milestone.UpdatedAt = time.Now().UTC()
	if err := repo.Save(milestone); err != nil {
		return "", err
	}
	return path, nil
}
