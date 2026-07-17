package service

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/example/portfolio-cli/internal/domain"
	"github.com/example/portfolio-cli/internal/markdown"
	"github.com/example/portfolio-cli/internal/template"
)

type Service struct {
	repo     *markdown.Repository
	renderer *template.Renderer
}

func New(repo *markdown.Repository, renderer *template.Renderer) *Service {
	return &Service{repo: repo, renderer: renderer}
}

var slugRx = regexp.MustCompile(`[^a-z0-9]+`)

func Slug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = slugRx.ReplaceAllString(s, "-")
	return strings.Trim(s, "-")
}
func newID(kind domain.Kind) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	prefix := "iss"
	if kind == domain.KindEpic {
		prefix = "epc"
	}
	return fmt.Sprintf("%s_%s", prefix, hex.EncodeToString(b))
}

type CreateInput struct {
	Kind                                                 domain.Kind
	Title, Project, Group, Parent, Template, Description string
	Labels                                               []string
}

func (s *Service) Create(in CreateInput) (*domain.WorkItem, error) {
	now := time.Now().UTC()
	templateName := in.Template
	if templateName == "" {
		templateName = s.renderer.DefaultTemplate(in.Kind)
	}
	item := &domain.WorkItem{ID: newID(in.Kind), Slug: Slug(in.Title), Kind: in.Kind, Title: in.Title, Project: in.Project, Group: in.Group, Parent: in.Parent, Template: templateName, Labels: in.Labels, State: "open", CreatedAt: now, UpdatedAt: now, Description: in.Description}
	if item.Description == "" && item.Template != "" {
		d, err := s.renderer.Render(item)
		if err != nil {
			return nil, err
		}
		item.Description = d
	}
	if err := s.repo.Save(item); err != nil {
		return nil, err
	}
	return item, nil
}
func (s *Service) List(kind domain.Kind) ([]*domain.WorkItem, error) { return s.repo.List(kind) }
func (s *Service) Close(kind domain.Kind, ref string) (*domain.WorkItem, error) {
	item, err := s.repo.Find(kind, ref)
	if err != nil {
		return nil, err
	}
	item.State = "closed"
	item.UpdatedAt = time.Now().UTC()
	return item, s.repo.Save(item)
}

func (s *Service) IssuesByEpic(ref string) (*domain.WorkItem, []*domain.WorkItem, error) {
	epic, err := s.repo.Find(domain.KindEpic, ref)
	if err != nil {
		return nil, nil, err
	}
	issues, err := s.repo.List(domain.KindIssue)
	if err != nil {
		return nil, nil, err
	}
	children := make([]*domain.WorkItem, 0)
	for _, issue := range issues {
		parent := strings.TrimSpace(issue.Parent)
		if parent == epic.ID || parent == epic.Slug {
			children = append(children, issue)
		}
	}
	return epic, children, nil
}
