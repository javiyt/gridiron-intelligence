// Package reconcile implements caller-owned incremental story state and
// deterministic story reconciliation (ticket #30, ARCHITECTURE.md B9).
//
// The state is a pure value the caller owns: every operation (add,
// correction, remove/reprocess) is a pure function returning a new state
// and never mutates its receiver or performs I/O. There is no persistence,
// no database and no global state in the core — the consumer stores and
// versions the state however it likes. Story structure is always derived
// from the article set via the conservative complete-link grouping of
// internal/matching (ticket #29), so incremental results agree with batch
// results for the same article set.
//
// Contract:
//
//   - Idempotency: reprocessing an article with identical features is a
//     no-op (the state, including its Version, is returned unchanged).
//     Replaying the same operation sequence always produces the same
//     final state, byte for byte.
//   - Ordering: the stored article set is kept in the canonical order
//     (PublishedAt, id, url, title), so states built from the same article
//     set in different insertion orders are equal values.
//   - Version: Version counts state-changing operations only; no-op
//     replays do not advance it. Version is caller metadata for
//     compatibility checks, not a logical clock.
//   - Conflicts: last operation wins per article id — there is no CRDT or
//     merge semantics; a sequence of conflicting corrections resolves
//     deterministically to the correction applied last.
package reconcile

import (
	"errors"
	"reflect"
	"sort"
	"strings"

	"github.com/javiyt/gridiron-intelligence/internal/domain"
	"github.com/javiyt/gridiron-intelligence/internal/matching"
)

// Sentinel errors of the pure operations.
var (
	// ErrEmptyArticleID rejects features without an article id: the id is
	// the caller-owned stable reference across incremental operations.
	ErrEmptyArticleID = errors.New("reconcile: article id is required")
	// ErrUnknownArticle rejects corrections of articles absent from the
	// state (use Add to introduce new articles).
	ErrUnknownArticle = errors.New("reconcile: unknown article id")
)

// State is the caller-owned incremental clustering state: the article set
// (kept in canonical order) plus the Version counter. Article/event links
// are preserved because features are stored whole. States are values:
// operations never mutate the receiver.
type State struct {
	Articles []domain.Features `json:"articles"`
	Version  int               `json:"version"`
}

// StoryMerge reports one or more previous story clusters fully absorbed
// into one new cluster. From holds the previous cluster ids sorted.
type StoryMerge struct {
	Into string   `json:"into"`
	From []string `json:"from"`
}

// StorySplit reports one previous story cluster whose articles now span
// two or more new clusters. Into holds the new cluster ids sorted.
type StorySplit struct {
	From string   `json:"from"`
	Into []string `json:"into"`
}

// StoryRelationChange reports one partial-relationship change between two
// stories. A and B are the member article ids of the two stories (each
// sorted); an empty Before or After decision means the relationship did
// not exist on that side.
type StoryRelationChange struct {
	A      []string        `json:"a"`
	B      []string        `json:"b"`
	Before domain.Decision `json:"before,omitempty"`
	After  domain.Decision `json:"after,omitempty"`
}

// StoryMembershipChange reports one article's story membership change
// between two states: the cluster it belonged to before ("" when it was
// not clustered or did not exist) and after ("" when it left every story).
type StoryMembershipChange struct {
	ArticleID string `json:"article_id"`
	Before    string `json:"before,omitempty"`
	After     string `json:"after,omitempty"`
}

// StoryDelta is the non-destructive reconciliation report between two
// states: merges, splits, membership changes and related-story changes.
// It never mutates anything; it only describes what the derived story
// structure changed.
type StoryDelta struct {
	Merges          []StoryMerge            `json:"merges,omitempty"`
	Splits          []StorySplit            `json:"splits,omitempty"`
	Memberships     []StoryMembershipChange `json:"memberships,omitempty"`
	RelationChanges []StoryRelationChange   `json:"relation_changes,omitempty"`
}

// Empty reports whether the delta describes no story-structure change.
func (d StoryDelta) Empty() bool {
	return len(d.Merges) == 0 && len(d.Splits) == 0 && len(d.Memberships) == 0 && len(d.RelationChanges) == 0
}

// sortArticles keeps the stored set in the canonical order shared with
// matching.Cluster/Group, making the state a function of the article set.
func sortArticles(v []domain.Features) {
	sort.SliceStable(v, func(i, j int) bool {
		a, b := v[i].Article, v[j].Article
		if !a.PublishedAt.Equal(b.PublishedAt) {
			return a.PublishedAt.Before(b.PublishedAt)
		}
		if a.ID != b.ID {
			return a.ID < b.ID
		}
		if a.URL != b.URL {
			return a.URL < b.URL
		}
		return a.Title < b.Title
	})
}

func indexOf(fs []domain.Features, id string) int {
	for i, f := range fs {
		if f.Article.ID == id {
			return i
		}
	}
	return -1
}

// clone copies the state slice (never mutating the receiver's backing
// array). Features are treated as immutable values by the whole package.
func (s State) clone() []domain.Features {
	out := append([]domain.Features(nil), s.Articles...)
	sortArticles(out)
	return out
}

// Add introduces or reprocesses articles. Reprocessing an existing id with
// identical features is a no-op (idempotent replay); identical-id features
// that differ are a correction (last write wins). New ids are appended.
func Add(s State, features ...domain.Features) (State, error) {
	out := State{Articles: s.clone()}
	for _, f := range features {
		if f.Article.ID == "" {
			return State{}, ErrEmptyArticleID
		}
		if i := indexOf(out.Articles, f.Article.ID); i >= 0 {
			if reflect.DeepEqual(out.Articles[i], f) {
				continue // idempotent reprocessing: no change
			}
			out.Articles[i] = f // correction via re-add: last write wins
		} else {
			out.Articles = append(out.Articles, f)
		}
	}
	sortArticles(out.Articles) // canonical order: state is a function of the set
	out.Version = s.Version
	if !reflect.DeepEqual(out.Articles, s.clone()) {
		out.Version++ // one state-changing operation
	}
	return out, nil
}

// Correct replaces one article's features (same id). Correcting an absent
// article is rejected with ErrUnknownArticle; correcting with identical
// features is a no-op. Conflicting corrections resolve last-operation-wins.
func Correct(s State, corrected domain.Features) (State, error) {
	if corrected.Article.ID == "" {
		return State{}, ErrEmptyArticleID
	}
	out := State{Articles: s.clone(), Version: s.Version}
	i := indexOf(out.Articles, corrected.Article.ID)
	if i < 0 {
		return State{}, ErrUnknownArticle
	}
	if reflect.DeepEqual(out.Articles[i], corrected) {
		return out, nil
	}
	out.Articles[i] = corrected
	out.Version++
	return out, nil
}

// Remove drops one article (reprocessing the pipeline without it).
// Removing an absent id is an idempotent no-op.
func Remove(s State, articleID string) (State, error) {
	out := State{Articles: s.clone(), Version: s.Version}
	i := indexOf(out.Articles, articleID)
	if i < 0 {
		return out, nil
	}
	out.Articles = append(out.Articles[:i], out.Articles[i+1:]...)
	out.Version++
	return out, nil
}

// Clusters derives the story structure of the state with the conservative
// complete-link grouping (ticket #29): for the same article set, the
// result equals the batch Group result.
func Clusters(cfg domain.Config, s State) domain.GroupResult {
	return matching.Group(cfg, s.Articles)
}

// relKey is the order-insensitive key of a partial relationship: both
// stories' sorted member ids, ordered against each other.
func relKey(a, b []string) (string, []string, []string) {
	ka := strings.Join(a, ",")
	kb := strings.Join(b, ",")
	if ka <= kb {
		return ka + "\x00" + kb, a, b
	}
	return kb + "\x00" + ka, b, a
}

func memberIDs(c domain.StoryCluster) []string {
	out := make([]string, 0, len(c.Members))
	for _, m := range c.Members {
		out = append(out, m.ArticleID)
	}
	sort.Strings(out)
	return out
}

// Reconcile compares the derived story structure of two states and reports
// merges, splits and related-story changes deterministically. It is a pure
// function: identical state pairs always produce identical deltas.
func Reconcile(cfg domain.Config, prev, next State) StoryDelta {
	before := Clusters(cfg, prev)
	after := Clusters(cfg, next)
	var d StoryDelta

	// Merges: new clusters that fully absorb two or more previous clusters.
	for _, nc := range after.Clusters {
		nm := memberIDs(nc)
		set := map[string]bool{}
		for _, id := range nm {
			set[id] = true
		}
		var from []string
		for _, oc := range before.Clusters {
			om := memberIDs(oc)
			hits := 0
			for _, id := range om {
				if set[id] {
					hits++
				}
			}
			if hits == len(om) && hits > 0 {
				from = append(from, oc.ID)
			}
		}
		if len(from) >= 2 {
			sort.Strings(from)
			d.Merges = append(d.Merges, StoryMerge{Into: nc.ID, From: from})
		}
	}
	// Splits: previous clusters whose articles span two or more new
	// clusters.
	for _, oc := range before.Clusters {
		om := memberIDs(oc)
		spanned := map[string]bool{}
		for _, nc := range after.Clusters {
			nm := map[string]bool{}
			for _, id := range memberIDs(nc) {
				nm[id] = true
			}
			for _, id := range om {
				if nm[id] {
					spanned[nc.ID] = true
					break
				}
			}
		}
		if len(spanned) >= 2 {
			into := make([]string, 0, len(spanned))
			for id := range spanned {
				into = append(into, id)
			}
			sort.Strings(into)
			d.Splits = append(d.Splits, StorySplit{From: oc.ID, Into: into})
		}
	}
	// Membership changes: per article id, the cluster it belonged to before
	// versus after (join, departure, move or removal).
	membershipOf := func(g domain.GroupResult) map[string]string {
		out := map[string]string{}
		for _, c := range g.Clusters {
			for _, m := range c.Members {
				out[m.ArticleID] = c.ID
			}
		}
		return out
	}
	mb, ma := membershipOf(before), membershipOf(after)
	ids := map[string]bool{}
	for id := range mb {
		ids[id] = true
	}
	for id := range ma {
		ids[id] = true
	}
	idList := make([]string, 0, len(ids))
	for id := range ids {
		idList = append(idList, id)
	}
	sort.Strings(idList)
	for _, id := range idList {
		if mb[id] != ma[id] {
			d.Memberships = append(d.Memberships, StoryMembershipChange{ArticleID: id, Before: mb[id], After: ma[id]})
		}
	}
	// Relation changes: partials keyed by member sets (cluster ids are
	// derived and may shift when ids change, member sets do not).
	type rel struct {
		a, b   []string
		before domain.Decision
		after  domain.Decision
	}
	seen := map[string]*rel{}
	order := []string{}
	record := func(key string, a, b []string, dec domain.Decision, isAfter bool) {
		r, ok := seen[key]
		if !ok {
			r = &rel{a: a, b: b}
			seen[key] = r
			order = append(order, key)
		}
		if isAfter {
			r.after = dec
		} else {
			r.before = dec
		}
	}
	for _, p := range before.Partials {
		key, a, b := relKey(memberIDs(findCluster(before, p.A)), memberIDs(findCluster(before, p.B)))
		record(key, a, b, p.Decision, false)
	}
	for _, p := range after.Partials {
		key, a, b := relKey(memberIDs(findCluster(after, p.A)), memberIDs(findCluster(after, p.B)))
		record(key, a, b, p.Decision, true)
	}
	sort.Strings(order)
	for _, key := range order {
		r := seen[key]
		if r.before != r.after {
			d.RelationChanges = append(d.RelationChanges, StoryRelationChange{A: r.a, B: r.b, Before: r.before, After: r.after})
		}
	}
	return d
}

func findCluster(g domain.GroupResult, id string) domain.StoryCluster {
	for _, c := range g.Clusters {
		if c.ID == id {
			return c
		}
	}
	return domain.StoryCluster{}
}
