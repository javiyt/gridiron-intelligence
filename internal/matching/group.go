package matching

import (
	"context"
	"fmt"
	"strings"

	"github.com/javiyt/gridiron-intelligence/internal/diagnostics"
	"github.com/javiyt/gridiron-intelligence/internal/domain"
)

// Group performs conservative story grouping over a bounded batch
// (ticket #29, ARCHITECTURE.md B6). It applies the same greedy
// complete-link policy as Cluster — an article joins a cluster only when
// it matches as duplicate/same_story with every member — so shared event
// subsets and transitive bridges never fuse stories (A:{X}, B:{X,Y},
// C:{Y} yields clusters {A,B} and {C}, never one cluster).
//
// Unlike Cluster, Group additionally:
//
//   - assigns each cluster a stable, reproducible id ("c:" plus the
//     lowest member article id);
//   - records the deterministic reason every article joined or remained
//     separate;
//   - records partial relationships (related/candidate decisions between
//     two clusters) without merging them.
//
// Output is a pure function of the fixed input set and configuration:
// the input is canonically sorted (PublishedAt, id, url, title) and every
// emitted order is derived from that sort, so any permutation of the input
// produces identical results. Pairwise decisions across clusters are
// computed over all member pairs (bounded batches only; the scan is
// quadratic by design and documented as a complete-link tradeoff).
func Group(cfg domain.Config, features []domain.Features) domain.GroupResult {
	result, _ := group(nil, cfg, features)
	return result
}

// GroupContext is Group with cooperative cancellation (ticket #36). The
// context is inspected once per article, before its pairwise comparisons;
// cancelling a batch in flight returns ctx.Err() and no partial grouping.
// GroupContext does not enforce configured limits — the engine does that, so
// the bound applies to every entry point.
func GroupContext(ctx context.Context, cfg domain.Config, features []domain.Features) (domain.GroupResult, error) {
	if err := ctx.Err(); err != nil {
		return domain.GroupResult{}, err
	}
	result, cancelled := group(stopFunc(ctx), cfg, features)
	if cancelled {
		return domain.GroupResult{}, ctx.Err()
	}
	return result, nil
}

// stopFunc reports whether the context has been cancelled. It is cheap (an
// atomic load), so it is safe to call on every article of a quadratic scan.
func stopFunc(ctx context.Context) func() bool {
	return func() bool { return ctx.Err() != nil }
}

// group is the shared implementation. A nil stop never cancels, which is what
// keeps the cancellation-free entry point allocation- and branch-free.
func group(stop func() bool, cfg domain.Config, features []domain.Features) (domain.GroupResult, bool) {
	// Structured clustering diagnostics (ticket #37): one entry per merged
	// cluster and one per partial relationship kept separate. They are
	// derived from the decisions already computed, so they can never change
	// a clustering, and they never carry source article text.
	diag := diagnostics.NewSet(cfg.Limits.Resolve().MaxDiagnostics)
	v := append([]domain.Features(nil), features...)
	sortFeatures(v)
	var clusters [][]domain.Features
	for _, f := range v {
		if stop != nil && stop() {
			return domain.GroupResult{}, true
		}
		added := false
		for i, c := range clusters {
			ok := true
			for _, member := range c {
				d := match(cfg, member, f).Decision
				if d != domain.SameStory && d != domain.Duplicate {
					ok = false
					break
				}
			}
			if ok {
				clusters[i] = append(clusters[i], f)
				added = true
				break
			}
		}
		if !added {
			clusters = append(clusters, []domain.Features{f})
		}
	}
	// Stable ids and member order: canonical sort within each cluster;
	// clusters themselves keep order of first appearance in sorted input.
	out := domain.GroupResult{Clusters: make([]domain.StoryCluster, 0, len(clusters))}
	keys := make([]string, len(clusters))
	for i, c := range clusters {
		m := append([]domain.Features(nil), c...)
		sortFeatures(m)
		id := "c:" + m[0].Article.ID
		keys[i] = id
		sc := domain.StoryCluster{ID: id}
		for _, f := range m {
			sc.Members = append(sc.Members, domain.StoryMember{ArticleID: f.Article.ID})
		}
		out.Clusters = append(out.Clusters, sc)
	}
	// Partial relationships between clusters: the strongest pairwise
	// decision (candidate or better) across all member pairs, with the
	// reason of the strongest pair. Ordered deterministically by the
	// cluster-id pair in output order.
	strength := map[domain.Decision]int{domain.Separate: 0, domain.Candidate: 1, domain.Related: 2, domain.Duplicate: 3, domain.SameStory: 4}
	type best struct {
		d domain.Decision
		m domain.Match
	}
	for i := range clusters {
		for j := i + 1; j < len(clusters); j++ {
			var b best
			for _, fa := range clusters[i] {
				for _, fb := range clusters[j] {
					m := match(cfg, fa, fb)
					if strength[m.Decision] > strength[b.d] {
						b = best{d: m.Decision, m: m}
					}
				}
			}
			if strength[b.d] >= strength[domain.Candidate] {
				out.Partials = append(out.Partials, domain.StoryPartial{
					A:        keys[i],
					B:        keys[j],
					Decision: b.d,
					Reason:   strings.Join(b.m.Reasons, "; "),
				})
			}
		}
	}
	// Member reasons: cluster members joined under complete-link agreement;
	// singletons record the strongest decision against every article of
	// every other cluster (deterministic first-found scan in output order).
	for i, c := range out.Clusters {
		if len(c.Members) > 1 {
			for k := range c.Members {
				c.Members[k].Reason = "joined: duplicate/same_story with every member (complete-link)"
			}
			continue
		}
		solo := clusters[i][0]
		var b best
		for j, other := range clusters {
			if j == i {
				continue
			}
			for _, of := range other {
				m := match(cfg, solo, of)
				if strength[m.Decision] > strength[b.d] {
					b = best{d: m.Decision, m: m}
				}
			}
		}
		reason := "separate: no partner in this batch"
		switch b.d {
		case domain.Related:
			reason = "separate: related articles only (shared event subset; complete-link forbids merging)"
		case domain.Candidate:
			reason = "separate: text-similarity candidate only (review evidence; never merged)"
		case domain.Duplicate, domain.SameStory:
			reason = "separate: unreachable under complete-link ordering"
		}
		out.Clusters[i].Members[0].Reason = reason
	}

	// Coded evidence for the decisions above: a false-merge investigation
	// starts here, because each merged cluster names its members and the
	// agreement that allowed the merge, and each kept-separate pair names
	// the relationship complete-link refused to act on.
	for _, c := range out.Clusters {
		if len(c.Members) < 2 {
			continue
		}
		ids := make([]string, 0, len(c.Members))
		for _, m := range c.Members {
			ids = append(ids, m.ArticleID)
		}
		diag.Add(diagnostics.Diagnostic{
			Code:       diagnostics.CodeClusterMerged,
			Severity:   diagnostics.SeverityInfo,
			Message:    fmt.Sprintf("%d articles merged under complete-link duplicate/same_story agreement", len(ids)),
			Tag:        c.Members[1].Reason,
			MemberIDs:  ids,
			EventIndex: -1,
			Start:      -1,
			End:        -1,
		})
	}
	for _, p := range out.Partials {
		diag.Add(diagnostics.Diagnostic{
			Code:       diagnostics.CodePartialRelationship,
			Severity:   diagnostics.SeverityInfo,
			Message:    "clusters kept separate: the relationship is review evidence, never a merge",
			Tag:        string(p.Decision),
			MemberIDs:  []string{p.A, p.B},
			EventIndex: -1,
			Start:      -1,
			End:        -1,
		})
	}
	out.Diagnostics = diag.Items()
	return out, false
}
