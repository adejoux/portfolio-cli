package server

import (
	"net/http"
	"strings"

	gitlabremote "github.com/adejoux/portfolio-cli/internal/remote/gitlab"
)

type BoardStatusDTO struct {
	ID       string `json:"id,omitempty"`
	Name     string `json:"name"`
	Category string `json:"category,omitempty"`
}

var boardFallbackStatuses = []string{"To do", "In progress", "Done", "Won't do", "Duplicate"}

func mergeBoardStatusNames(remote []gitlabremote.WorkItemStatus) []BoardStatusDTO {
	seen := map[string]bool{}
	out := make([]BoardStatusDTO, 0, len(remote)+len(boardFallbackStatuses))
	add := func(id, name, category string) {
		name = strings.TrimSpace(name)
		if name == "" {
			return
		}
		key := strings.ToLower(name)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, BoardStatusDTO{ID: id, Name: name, Category: category})
	}
	for _, status := range remote {
		add(status.ID, status.Name, status.Category)
	}
	for _, name := range boardFallbackStatuses {
		add("", name, "")
	}
	return out
}

func (s *Server) handleRemoteStatuses(w http.ResponseWriter, r *http.Request) {
	remoteName, err := s.requestedRemote(r.PathValue("remote"))
	if err != nil {
		writeProblem(w, http.StatusBadRequest, err.Error())
		return
	}
	client, err := gitlabremote.New(s.cfg.Remotes[remoteName])
	if err != nil {
		writeProblem(w, http.StatusBadGateway, err.Error())
		return
	}
	remoteStatuses, err := client.AllowedStatuses(r.Context())
	if err != nil {
		writeProblem(w, http.StatusBadGateway, err.Error())
		return
	}

	snapshot := s.readModel.Snapshot()
	writeJSONRevision(w, http.StatusOK, snapshot.Revision, map[string]any{
		"remote":   remoteName,
		"statuses": mergeBoardStatusNames(remoteStatuses),
	})
}
