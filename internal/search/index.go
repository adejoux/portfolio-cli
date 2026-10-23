package search

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/adejoux/portfolio-cli/internal/domain"
	_ "modernc.org/sqlite"
)

type Index struct {
	path string
}

type Filters struct {
	Kind    domain.Kind
	State   string
	Project string
	Label   string
	Limit   int
}

type Result struct {
	ID          string
	Slug        string
	Kind        domain.Kind
	Title       string
	Project     string
	State       string
	Parent      string
	Path        string
	Description string
	Rank        float64
}

func New(root string) *Index {
	return &Index{path: filepath.Join(root, ".portfolio", "search.db")}
}

func (i *Index) Path() string { return i.path }

func (i *Index) open() (*sql.DB, error) {
	if err := os.MkdirAll(filepath.Dir(i.path), 0o755); err != nil {
		return nil, fmt.Errorf("create search directory: %w", err)
	}
	db, err := sql.Open("sqlite", i.path)
	if err != nil {
		return nil, fmt.Errorf("open search index: %w", err)
	}
	if _, err := db.Exec(`PRAGMA journal_mode=WAL; PRAGMA busy_timeout=5000;`); err != nil {
		db.Close()
		return nil, fmt.Errorf("configure search index: %w", err)
	}
	if err := createSchema(db); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func createSchema(db *sql.DB) error {
	var version int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return fmt.Errorf("read search schema version: %w", err)
	}
	if version < 3 {
		if _, err := db.Exec(`DROP TABLE IF EXISTS work_items_fts; PRAGMA user_version=3;`); err != nil {
			return fmt.Errorf("migrate search schema: %w", err)
		}
	}
	statements := []string{
		`CREATE TABLE IF NOT EXISTS search_meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);`,
		`CREATE VIRTUAL TABLE IF NOT EXISTS work_items_fts USING fts5(
            id UNINDEXED,
            slug,
            kind UNINDEXED,
            state UNINDEXED,
            title,
            description,
            project_id UNINDEXED,
            project,
            parent,
            template,
            labels,
            assignees,
            path UNINDEXED,
            tokenize='unicode61 remove_diacritics 2'
        );`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			return fmt.Errorf("create search schema: %w", err)
		}
	}
	return nil
}

func (i *Index) Rebuild(ctx context.Context, items []*domain.WorkItem) error {
	return i.RebuildWithProjects(ctx, items, nil)
}

func (i *Index) RebuildWithProjects(ctx context.Context, items []*domain.WorkItem, projects []*domain.Project) error {
	db, err := i.open()
	if err != nil {
		return err
	}
	defer db.Close()

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin index rebuild: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `DELETE FROM work_items_fts`); err != nil {
		return fmt.Errorf("clear search index: %w", err)
	}
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO work_items_fts(
        id, slug, kind, state, title, description, project_id, project,
        parent, template, labels, assignees, path
    ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return fmt.Errorf("prepare index insert: %w", err)
	}
	defer stmt.Close()

	projectText := map[string]string{}
	for _, project := range projects {
		projectText[project.ID] = strings.Join([]string{project.ID, project.Name, project.Description, project.GitLab.Path, strings.Join(project.Defaults.Labels, " "), strings.Join(project.Owners, " ")}, " ")
	}
	sort.Slice(items, func(a, b int) bool { return items[a].ID < items[b].ID })
	for _, item := range items {
		searchableProject := item.Project
		if text := projectText[item.Project]; text != "" {
			searchableProject = text
		}
		if _, err := stmt.ExecContext(ctx,
			item.ID,
			item.Slug,
			string(item.Kind),
			item.State,
			item.Title,
			item.Description,
			item.Project,
			searchableProject,
			item.Parent,
			item.Template,
			strings.Join(item.Labels, " "),
			strings.Join(item.Assignees, " "),
			item.Path,
		); err != nil {
			return fmt.Errorf("index %s %s: %w", item.Kind, item.ID, err)
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO search_meta(key, value) VALUES('item_count', ?)
        ON CONFLICT(key) DO UPDATE SET value=excluded.value`, len(items)); err != nil {
		return fmt.Errorf("update index metadata: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit index rebuild: %w", err)
	}
	return nil
}

func (i *Index) Search(ctx context.Context, query string, filters Filters) ([]Result, error) {
	if strings.TrimSpace(query) == "" {
		return nil, errors.New("search query cannot be empty")
	}
	db, err := i.open()
	if err != nil {
		return nil, err
	}
	defer db.Close()

	limit := filters.Limit
	if limit <= 0 {
		limit = 50
	}

	sqlQuery := `SELECT id, slug, kind, title, project_id, state, parent, path,
        snippet(work_items_fts, 5, '**', '**', ' … ', 18), bm25(work_items_fts, 4.0, 1.5, 1.0, 1.0, 1.0, 1.0, 1.0, 1.0)
        FROM work_items_fts WHERE work_items_fts MATCH ?`
	args := []any{query}
	if filters.Kind != "" {
		sqlQuery += ` AND kind = ?`
		args = append(args, string(filters.Kind))
	}
	if filters.State != "" {
		sqlQuery += ` AND state = ?`
		args = append(args, filters.State)
	}
	if filters.Project != "" {
		sqlQuery += ` AND project_id = ?`
		args = append(args, filters.Project)
	}
	if filters.Label != "" {
		sqlQuery += ` AND labels MATCH ?`
		args = append(args, quoteFTSTerm(filters.Label))
	}
	sqlQuery += ` ORDER BY bm25(work_items_fts, 4.0, 1.5, 1.0, 1.0, 1.0, 1.0, 1.0, 1.0), title LIMIT ?`
	args = append(args, limit)

	rows, err := db.QueryContext(ctx, sqlQuery, args...)
	if err != nil {
		return nil, fmt.Errorf("search index: %w", err)
	}
	defer rows.Close()

	var results []Result
	for rows.Next() {
		var result Result
		var kind string
		if err := rows.Scan(&result.ID, &result.Slug, &kind, &result.Title, &result.Project,
			&result.State, &result.Parent, &result.Path, &result.Description, &result.Rank); err != nil {
			return nil, fmt.Errorf("read search result: %w", err)
		}
		result.Kind = domain.Kind(kind)
		results = append(results, result)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate search results: %w", err)
	}
	return results, nil
}

func LiteralQuery(input string) string {
	fields := strings.Fields(input)
	quoted := make([]string, 0, len(fields))
	for _, field := range fields {
		quoted = append(quoted, quoteFTSTerm(field))
	}
	return strings.Join(quoted, " AND ")
}

func quoteFTSTerm(value string) string {
	return `"` + strings.ReplaceAll(value, `"`, `""`) + `"`
}
