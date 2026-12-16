// The consumer's own persistence. This library returns values; deciding what to
// store, where and when is the consumer's job, and this file is the whole of
// that decision for phins-news-engine.
//
// Nothing here is a library capability. There is no database, no feed reader and
// no publication step anywhere in this module: the consumer marshals values it
// already has into a document it owns.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	gi "github.com/javiyt/gridiron-intelligence"
)

// storeEntry is one story as the consumer stores it after a run. The consumer
// keeps its own identifiers and its own field names; the library's shapes are
// flattened into plain values so the store does not depend on the library's
// future internals.
type storeEntry struct {
	ID          string `json:"id"`
	Competition string `json:"competition"`
	Action      string `json:"action,omitempty"`
	Team        string `json:"team,omitempty"`
	Person      string `json:"person,omitempty"`
	EventDate   string `json:"event_date,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
	Cluster     string `json:"cluster"`
}

// storeDocument is the consumer's persisted result for one run.
type storeDocument struct {
	// ContractVersion is recorded so a stored result can be traced back to the
	// API version that produced it.
	ContractVersion string       `json:"contract_version"`
	Entries         []storeEntry `json:"entries"`
	Clusters        [][]string   `json:"clusters"`
}

// store is the consumer's persistence target. It owns the directory and the
// file name; the library is never told either exists.
type store struct {
	dir  string
	name string
}

// newStore returns the consumer's store for a directory it owns.
func newStore(dir string) (*store, error) {
	if dir == "" {
		return nil, fmt.Errorf("the consumer was given no store directory")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("creating the store directory: %w", err)
	}
	return &store{dir: dir, name: "run.json"}, nil
}

// path is where the consumer writes. The consumer's directory is outside this
// repository, which is the point: a run of this consumer must not leave a
// single file behind in the library's tree.
func (s *store) path() string { return filepath.Join(s.dir, s.name) }

// save writes the document and reports its size. Entries are sorted so two runs
// produce byte-identical files: a consumer that stores results needs
// reproducibility to be able to tell a real change from noise.
func (s *store) save(doc storeDocument) (int, error) {
	// Sorted in place rather than in a copy: what the consumer writes is what it
	// must read back, and a consumer that stores results needs reproducibility to
	// tell a real change from noise.
	sort.Slice(doc.Entries, func(i, j int) bool { return doc.Entries[i].ID < doc.Entries[j].ID })

	body, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return 0, fmt.Errorf("marshalling the store document: %w", err)
	}
	body = append(body, '\n')
	if err := os.WriteFile(s.path(), body, 0o644); err != nil { // #nosec G306 -- the consumer owns this file
		return 0, fmt.Errorf("writing the store document: %w", err)
	}
	return len(body), nil
}

// load reads the document back, so the consumer can prove what it wrote is what
// it reads.
func (s *store) load() (storeDocument, error) {
	body, err := os.ReadFile(s.path()) // #nosec G304 -- the consumer owns this file
	if err != nil {
		return storeDocument{}, fmt.Errorf("reading the store document: %w", err)
	}
	var doc storeDocument
	if err := json.Unmarshal(body, &doc); err != nil {
		return storeDocument{}, fmt.Errorf("unmarshalling the store document: %w", err)
	}
	return doc, nil
}

// bytes is the size of what is currently stored, for the evidence report.
func (s *store) bytes() (int, error) {
	info, err := os.Stat(s.path())
	if err != nil {
		return 0, fmt.Errorf("statting the store document: %w", err)
	}
	return int(info.Size()), nil
}

// buildDocument flattens a run into the consumer's stored shape. It reads only
// values the public API returned.
func buildDocument(cfgVersion string, articles []gi.Article, features []gi.Features, clusters [][]string) (storeDocument, error) {
	clusterOf := make(map[string]string)
	for i, cluster := range clusters {
		id := fmt.Sprintf("c%d", i)
		for _, articleID := range cluster {
			clusterOf[articleID] = id
		}
	}

	byID := make(map[string]gi.Features, len(features))
	for _, f := range features {
		byID[f.Article.ID] = f
	}

	doc := storeDocument{ContractVersion: cfgVersion, Clusters: [][]string{}}
	for _, article := range articles {
		entry := storeEntry{ID: article.ID, Competition: string(article.Competition), Cluster: ""}
		if id, ok := clusterOf[article.ID]; ok {
			entry.Cluster = id
		}
		if f, ok := byID[article.ID]; ok && len(f.Events) > 0 {
			event := f.Events[0]
			entry.Action = string(event.Action)
			entry.Team = string(event.Team)
			entry.Person = event.Person.Name
			entry.EventDate = event.EventDate
			if key, ok := gi.Fingerprint(event); ok {
				entry.Fingerprint = key
			}
		}
		doc.Entries = append(doc.Entries, entry)
	}
	return doc, nil
}
