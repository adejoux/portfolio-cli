package sync

// ForgetWorkItem removes everything the synchronization state of remoteName
// knows about a local work item: its baseline, a pending remote change and
// its membership of tracked collections. It is used when the item is deleted
// or unlinked locally, so the next plan does not reconcile a stale baseline.
func (s *Store) ForgetWorkItem(remoteName, localID, remoteID string) error {
	if s == nil {
		return nil
	}
	snapshot, err := s.Load(remoteName)
	if err != nil {
		return err
	}
	changed := false
	if _, ok := snapshot.Items[localID]; ok {
		delete(snapshot.Items, localID)
		changed = true
	}
	if remoteID != "" {
		if _, ok := snapshot.PendingRemoteChanges[remoteID]; ok {
			delete(snapshot.PendingRemoteChanges, remoteID)
			changed = true
		}
	}
	for key, collection := range snapshot.Collections {
		members := collection.Members[:0]
		for _, member := range collection.Members {
			if member.LocalID == localID || (remoteID != "" && member.RemoteID == remoteID) {
				changed = true
				continue
			}
			members = append(members, member)
		}
		collection.Members = members
		snapshot.Collections[key] = collection
	}
	if !changed {
		return nil
	}
	return s.Save(snapshot)
}

// FieldRemoteMissing is the only field of a blocked change whose GitLab work
// item is no longer returned: deleted, moved or inaccessible.
const FieldRemoteMissing = "remote missing"

// IsRemoteMissing reports whether c is blocked because its GitLab work item
// is no longer returned.
func (c Change) IsRemoteMissing() bool {
	return c.Action == ActionBlocked && len(c.Fields) == 1 && c.Fields[0] == FieldRemoteMissing
}

// ForgetMilestone removes the synchronization state of remoteName for a local
// milestone: its baseline and the collection of issues tracked under it. It
// is used when the milestone is deleted locally.
func (s *Store) ForgetMilestone(remoteName, localID string) error {
	if s == nil {
		return nil
	}
	snapshot, err := s.Load(remoteName)
	if err != nil {
		return err
	}
	changed := false
	if _, ok := snapshot.Items[localID]; ok {
		delete(snapshot.Items, localID)
		changed = true
	}
	key := CollectionKey(CollectionMilestone, localID)
	if _, ok := snapshot.Collections[key]; ok {
		delete(snapshot.Collections, key)
		changed = true
	}
	if !changed {
		return nil
	}
	return s.Save(snapshot)
}
