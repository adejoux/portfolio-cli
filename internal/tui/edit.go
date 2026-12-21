package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/service"
)

type editResultMsg struct {
	ID    string
	Kind  domain.Kind
	Title string
	Path  string
	Err   error
}

func (m Model) newContextualEditForm() (*createForm, error) {
	r, ok := m.selected()
	if !ok || r.Synthetic {
		return nil, fmt.Errorf("select an item to edit")
	}
	if r.Kind == "project" {
		p, err := m.projectRepo.Find(r.ID)
		if err != nil {
			return nil, err
		}
		f := m.newProjectForm()
		f.Title = "Edit project"
		f.Editing, f.OriginalID, f.OriginalTitle, f.OriginalPath = true, p.ID, p.Name, p.Path
		setFormValue(f, "name", p.Name)
		setFormValue(f, "remote", p.GitLab.Remote)
		setFormValue(f, "gitlab_path", p.GitLab.Path)
		setFormValue(f, "issue_template", p.Defaults.IssueTemplate)
		setFormValue(f, "workspace", p.Authoring.Workspace)
		setFormValue(f, "agents_file", p.Authoring.AgentsFile)
		setFormValue(f, "authoring_ref", p.Authoring.Ref)
		setFormValue(f, "labels", strings.Join(p.Defaults.Labels, ", "))
		setFormValue(f, "assignees", strings.Join(p.Defaults.Assignees, ", "))
		setFormValue(f, "owners", strings.Join(p.Owners, ", "))
		// Project IDs are stable and intentionally not editable.
		for i := range f.Fields {
			if f.Fields[i].Key == "id" {
				f.Fields = append(f.Fields[:i], f.Fields[i+1:]...)
				break
			}
		}
		f.Context = "Edit structured project fields. Project ID remains stable."
		return f, nil
	}
	if r.Kind == domain.KindMilestone {
		ms, err := m.milestoneRepo.Find(r.ID)
		if err != nil {
			return nil, err
		}
		f := m.newMilestoneForm()
		f.Title = "Edit milestone"
		f.Editing, f.OriginalID, f.OriginalTitle, f.OriginalPath = true, ms.ID, ms.Title, ms.Path
		setFormValue(f, "title", ms.Title)
		setFormValue(f, "start_date", ms.StartDate)
		setFormValue(f, "due_date", ms.DueDate)
		f.Fields = append(f.Fields, selectField("state", "State", []createOption{{Label: "active", Value: "active"}, {Label: "closed", Value: "closed"}}, ms.State, true))
		f.Context = "Edit structured milestone fields. Description stays in the external editor."
		return f, nil
	}
	item, err := m.itemsRepo.Find(r.Kind, r.ID)
	if err != nil {
		return nil, err
	}
	var f *createForm
	if item.Kind == domain.KindIssue {
		f = m.newIssueForm(item.Project, epicIDForRef(m.epics, item.Parent), milestoneIDForRef(m.milestones, item.Milestone))
		f.Title = "Edit issue"
	} else {
		f = m.newEpicForm(epicIDForRef(m.epics, item.Parent), milestoneIDForRef(m.milestones, item.Milestone))
		f.Title = "Edit epic"
	}
	f.Editing, f.OriginalID, f.OriginalTitle, f.OriginalPath = true, item.ID, item.Title, item.Path
	f.Description = item.Description
	setFormValue(f, "title", item.Title)
	setFormValue(f, "project", item.Project)
	setFormValue(f, "parent", epicIDForRef(m.epics, item.Parent))
	setFormValue(f, "milestone", milestoneIDForRef(m.milestones, item.Milestone))
	setFormValue(f, "status", item.Status)
	setFormValue(f, "weight", weightValue(item.Weight))
	setFormValue(f, "template", item.Template)
	setFormValue(f, "labels", strings.Join(item.Labels, ", "))
	setFormValue(f, "assignees", strings.Join(item.Assignees, ", "))
	f.Fields = append(f.Fields, createField{Key: "depends_on", Label: "Depends on", Kind: createText, Value: strings.Join(item.DependsOn, ", "), Hint: "comma-separated local IDs"})
	states := []createOption{{Label: "open", Value: "open"}, {Label: "closed", Value: "closed"}}
	f.Fields = append(f.Fields, selectField("state", "State", states, item.State, true))
	f.Context = "Edit structured fields directly. Use Shift+E for the Markdown description."
	return f, nil
}

func setFormValue(f *createForm, key, value string) {
	for i := range f.Fields {
		field := &f.Fields[i]
		if field.Key != key {
			continue
		}
		if field.Kind == createSelect || field.Kind == createPicker {
			for j, option := range field.Options {
				if option.Value == value {
					field.Selected = j
					return
				}
			}
		} else {
			field.Value = value
			if field.Input.Focused() {
				field.Input.SetValue(value)
			}
		}
		return
	}
}

func (m Model) editCmd(form createForm) tea.Cmd {
	return func() tea.Msg {
		if err := form.validate(); err != nil {
			return editResultMsg{Err: err}
		}
		now := time.Now().UTC()
		if form.Project {
			p, err := m.projectRepo.Find(form.OriginalID)
			if err != nil {
				return editResultMsg{Err: err}
			}
			name := form.fieldValue("name")
			if name != p.Name {
				if _, _, err := m.itemService.RenameProject(p.ID, name); err != nil {
					return editResultMsg{Err: err}
				}
				p, err = m.projectRepo.Find(p.ID)
				if err != nil {
					return editResultMsg{Err: err}
				}
			}
			p.GitLab = domain.ProjectGitLab{Remote: form.fieldValue("remote"), Path: form.fieldValue("gitlab_path")}
			p.Defaults = domain.ProjectDefaults{IssueTemplate: form.fieldValue("issue_template"), Labels: splitCSV(form.fieldValue("labels")), Assignees: splitCSV(form.fieldValue("assignees"))}
			p.Authoring = domain.ProjectAuthoring{Workspace: form.fieldValue("workspace"), AgentsFile: form.fieldValue("agents_file"), Ref: form.fieldValue("authoring_ref")}
			p.Owners = splitCSV(form.fieldValue("owners"))
			p.UpdatedAt = now
			if err := m.projectRepo.Save(p); err != nil {
				return editResultMsg{Err: err}
			}
			return editResultMsg{ID: p.ID, Kind: "project", Title: p.Name, Path: p.Path}
		}
		if form.Kind == domain.KindMilestone {
			ms, err := m.milestoneRepo.Find(form.OriginalID)
			if err != nil {
				return editResultMsg{Err: err}
			}
			oldPath := ms.Path
			title := strings.TrimSpace(form.fieldValue("title"))
			slug := service.Slug(title)
			if title == "" || slug == "" {
				return editResultMsg{Err: fmt.Errorf("milestone title is required")}
			}
			ms.Title, ms.Slug = title, slug
			ms.StartDate = form.fieldValue("start_date")
			ms.DueDate = form.fieldValue("due_date")
			ms.State = form.fieldValue("state")
			ms.UpdatedAt = now
			if err := m.milestoneRepo.Rename(ms, oldPath); err != nil {
				return editResultMsg{Err: err}
			}
			return editResultMsg{ID: ms.ID, Kind: domain.KindMilestone, Title: ms.Title, Path: ms.Path}
		}
		item, err := m.itemsRepo.Find(form.Kind, form.OriginalID)
		if err != nil {
			return editResultMsg{Err: err}
		}
		// Checked before the rename, which already writes the item.
		parent := form.fieldValue("parent")
		if parent != item.Parent {
			if parent, err = m.itemService.ResolveParent(item.ID, parent); err != nil {
				return editResultMsg{Err: err}
			}
		}
		title := strings.TrimSpace(form.fieldValue("title"))
		if title != item.Title {
			if _, err := m.itemService.RenameWorkItem(item.Kind, item.ID, title); err != nil {
				return editResultMsg{Err: err}
			}
			item, err = m.itemsRepo.Find(form.Kind, form.OriginalID)
			if err != nil {
				return editResultMsg{Err: err}
			}
		}
		if item.Kind == domain.KindIssue {
			project := form.fieldValue("project")
			if project == "" {
				return editResultMsg{Err: fmt.Errorf("project is required")}
			}
			if _, err := m.projectRepo.Find(project); err != nil {
				return editResultMsg{Err: err}
			}
			item.Project = project
			item.Status = form.fieldValue("status")
		}
		item.Parent = parent
		item.Milestone = form.fieldValue("milestone")
		item.Template = form.fieldValue("template")
		item.Weight = mustWeight(form.fieldValue("weight"))
		item.Labels = splitCSV(form.fieldValue("labels"))
		item.Description = form.Description
		item.Assignees = splitCSV(form.fieldValue("assignees"))
		item.DependsOn = splitCSV(form.fieldValue("depends_on"))
		item.State = form.fieldValue("state")
		item.UpdatedAt = now
		if err := m.itemsRepo.Save(item); err != nil {
			return editResultMsg{Err: err}
		}
		return editResultMsg{ID: item.ID, Kind: item.Kind, Title: item.Title, Path: item.Path}
	}
}
