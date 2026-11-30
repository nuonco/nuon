package prune

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

const childTagSeparator = "--"

type Manifest struct {
	Digest   string    `json:"digest"`
	Tags     []string  `json:"tags,omitempty"`
	PushedAt time.Time `json:"pushed_at"`
	Children []string  `json:"children,omitempty"`
	Subject  string    `json:"subject,omitempty"`
}

type Input struct {
	Manifests    []Manifest
	OwnedTags    []string
	OwnedPattern []string
	KeepTags     []string
	InUseTags    []string
	InUseDigests []string
	GracePeriod  time.Duration
	Now          time.Time
	MaxDeletes   int
}

type KeepReason string

const (
	KeepReasonUnowned  KeepReason = "unowned_tag"
	KeepReasonKeepTag  KeepReason = "keep_tag"
	KeepReasonInUse    KeepReason = "in_use"
	KeepReasonGrace    KeepReason = "grace_period"
	KeepReasonParent   KeepReason = "referenced_by_kept_index"
	KeepReasonSubject  KeepReason = "attached_to_kept_manifest"
	KeepReasonDanglers KeepReason = "unresolved_reference"
	KeepReasonUntagged KeepReason = "untagged_unreferenced"
)

type Deletion struct {
	Digest string   `json:"digest"`
	Tags   []string `json:"tags,omitempty"`
}

type Decision struct {
	Batches   [][]Deletion          `json:"batches"`
	Kept      map[string]KeepReason `json:"kept"`
	Truncated bool                  `json:"truncated"`
	Total     int                   `json:"total"`
}

func (d *Decision) Deletions() []Deletion {
	var out []Deletion
	for _, b := range d.Batches {
		out = append(out, b...)
	}
	return out
}

func Decide(in Input) (*Decision, error) {
	ownedSet := toSet(in.OwnedTags)
	patterns := make([]*regexp.Regexp, 0, len(in.OwnedPattern))
	for _, p := range in.OwnedPattern {
		re, err := regexp.Compile(p)
		if err != nil {
			return nil, fmt.Errorf("invalid owned tag pattern %q: %w", p, err)
		}
		patterns = append(patterns, re)
	}
	owned := func(tag string) bool {
		if ownedSet[tag] {
			return true
		}
		for _, re := range patterns {
			if re.MatchString(tag) {
				return true
			}
		}
		return false
	}
	keepTags := toSet(in.KeepTags)
	inUseTags := toSet(in.InUseTags)
	inUseDigests := toSet(in.InUseDigests)

	byDigest := make(map[string]Manifest, len(in.Manifests))
	for _, m := range in.Manifests {
		byDigest[m.Digest] = m
	}

	kept := map[string]KeepReason{}
	keep := func(digest string, reason KeepReason) bool {
		if _, ok := kept[digest]; ok {
			return false
		}
		kept[digest] = reason
		return true
	}

	referenced := map[string]bool{}
	for _, m := range in.Manifests {
		for _, child := range m.Children {
			referenced[child] = true
		}
	}

	for _, m := range in.Manifests {
		_, hasSubject := byDigest[m.Subject]
		switch {
		case len(m.Tags) == 0 && !referenced[m.Digest] && !hasSubject:
			keep(m.Digest, KeepReasonUntagged)
		case inUseDigests[m.Digest]:
			keep(m.Digest, KeepReasonInUse)
		case in.GracePeriod > 0 && in.Now.Sub(m.PushedAt) < in.GracePeriod:
			keep(m.Digest, KeepReasonGrace)
		}
		for _, tag := range m.Tags {
			base := baseTag(tag)
			switch {
			case !owned(tag) && !owned(base):
				keep(m.Digest, KeepReasonUnowned)
			case keepTags[tag] || keepTags[base]:
				keep(m.Digest, KeepReasonKeepTag)
			case inUseTags[tag] || inUseTags[base]:
				keep(m.Digest, KeepReasonInUse)
			}
		}
		for _, child := range m.Children {
			if _, ok := byDigest[child]; !ok {
				keep(m.Digest, KeepReasonDanglers)
			}
		}
	}

	for changed := true; changed; {
		changed = false
		for _, m := range in.Manifests {
			if _, ok := kept[m.Digest]; ok {
				for _, child := range m.Children {
					if _, ok := byDigest[child]; !ok {
						continue
					}
					if keep(child, KeepReasonParent) {
						changed = true
					}
				}
				continue
			}
			if m.Subject != "" {
				if _, ok := kept[m.Subject]; ok {
					if keep(m.Digest, KeepReasonSubject) {
						changed = true
					}
				}
			}
		}
	}

	parents := map[string][]string{}
	for _, m := range in.Manifests {
		if _, ok := kept[m.Digest]; ok {
			continue
		}
		for _, child := range m.Children {
			parents[child] = append(parents[child], m.Digest)
		}
		if m.Subject != "" {
			parents[m.Subject] = append(parents[m.Subject], m.Digest)
		}
	}

	var candidates []string
	for _, m := range in.Manifests {
		if _, ok := kept[m.Digest]; !ok {
			candidates = append(candidates, m.Digest)
		}
	}
	sort.Strings(candidates)

	selected := selectWithinBudget(candidates, parents, in.MaxDeletes)

	decision := &Decision{Kept: kept, Total: len(candidates)}
	done := map[string]bool{}
	remaining := len(selected)

	for remaining > 0 {
		var batch []Deletion
		for _, digest := range candidates {
			if !selected[digest] || done[digest] || !allDone(parents[digest], done) {
				continue
			}
			batch = append(batch, Deletion{Digest: digest, Tags: byDigest[digest].Tags})
		}
		if len(batch) == 0 {
			break
		}
		for _, d := range batch {
			done[d.Digest] = true
		}
		remaining -= len(batch)
		decision.Batches = append(decision.Batches, batch)
	}
	decision.Truncated = len(done) < len(candidates)

	return decision, nil
}

// selectWithinBudget picks whole manifest families that fit in budget.
func selectWithinBudget(candidates []string, parents map[string][]string, budget int) map[string]bool {
	isCandidate := toSet(candidates)
	kids := map[string][]string{}
	for _, child := range candidates {
		for _, p := range parents[child] {
			kids[p] = append(kids[p], child)
		}
	}

	selected := map[string]bool{}
	for _, root := range candidates {
		if selected[root] || len(parents[root]) > 0 {
			continue
		}
		family := map[string]bool{root: true}
		queue := []string{root}
		for len(queue) > 0 {
			d := queue[0]
			queue = queue[1:]
			for _, k := range kids[d] {
				if family[k] || selected[k] || !isCandidate[k] {
					continue
				}
				if allIn(parents[k], selected, family) {
					family[k] = true
					queue = append(queue, k)
				}
			}
		}
		if len(selected)+len(family) > budget {
			continue
		}
		for d := range family {
			selected[d] = true
		}
	}
	return selected
}

func allIn(digests []string, a, b map[string]bool) bool {
	for _, d := range digests {
		if !a[d] && !b[d] {
			return false
		}
	}
	return true
}

func baseTag(tag string) string {
	if i := strings.Index(tag, childTagSeparator); i > 0 {
		return tag[:i]
	}
	return tag
}

func allDone(digests []string, done map[string]bool) bool {
	for _, d := range digests {
		if !done[d] {
			return false
		}
	}
	return true
}

func toSet(vals []string) map[string]bool {
	out := make(map[string]bool, len(vals))
	for _, v := range vals {
		if v != "" {
			out[v] = true
		}
	}
	return out
}
