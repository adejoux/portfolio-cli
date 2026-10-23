package server

import (
	"net/http"

	"github.com/adejoux/portfolio-cli/internal/completion"
)

func (s *Server) handleCompletions(w http.ResponseWriter, _ *http.Request) {
	snap := s.readModel.Snapshot()
	groupPath := ""
	if remote, ok := s.cfg.Remotes[snap.Remote]; ok {
		groupPath = remote.GroupPath
	}
	catalog := completion.Build(snap, groupPath)
	catalog.IssueTemplates = completion.TemplateOptions(s.cfg.Storage.Root, s.cfg.Templates.IssuesDir)
	catalog.EpicTemplates = completion.TemplateOptions(s.cfg.Storage.Root, s.cfg.Templates.EpicsDir)
	writeJSONRevision(w, http.StatusOK, snap.Revision, catalog)
}
