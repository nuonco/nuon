package prune

import (
	"regexp"
	"sort"
	"strings"
	"time"
)

const childTagSeparator = "--"

var cosignTagPattern = regexp.MustCompile(`^sha256-([0-9a-f]{64})\.(sig|att|sbom)$`)

type Manifest struct {
	Digest   string    `json:"digest"`
	Tags     []string  `json:"tags,omitempty"`
	PushedAt time.Time `json:"pushed_at"`
	Children []string  `json:"children,omitempty"`
	Subject  string    `json:"subject,omitempty"`
	Locked   bool      `json:"locked,omitempty"`
}

type Input struct {
	Manifests    []Manifest
	OwnedTags    []string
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
	KeepReasonReferrer KeepReason = "has_kept_referrer"
	KeepReasonLocked   KeepReason = "delete_locked"
)

type Deletion struct {
	Repository string   `json:"repository,omitempty"`
	Digest     string   `json:"digest"`
	Tags       []string `json:"tags,omitempty"`
	After      []string `json:"-"`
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

func Decide(in Input) *Decision {
	ownedSet := toSet(in.OwnedTags)
	owned := func(tag string) bool {
		return ownedSet[tag]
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
	parentTags := map[string]map[string]bool{}
	for _, m := range in.Manifests {
		for _, child := range m.Children {
			referenced[child] = true
			if parentTags[child] == nil {
				parentTags[child] = map[string]bool{}
			}
			for _, tag := range m.Tags {
				parentTags[child][tag] = true
			}
		}
	}

	subjects := make(map[string]string, len(in.Manifests))
	for _, m := range in.Manifests {
		if s := subjectOf(m); s != "" {
			subjects[m.Digest] = s
		}
	}

	for _, m := range in.Manifests {
		subject, isReferrer := subjects[m.Digest]
		_, subjectPresent := byDigest[subject]
		switch {
		case m.Locked:
			keep(m.Digest, KeepReasonLocked)
		case inUseDigests[m.Digest]:
			keep(m.Digest, KeepReasonInUse)
		case isReferrer && m.Subject == "" && !subjectPresent:
			keep(m.Digest, KeepReasonDanglers)
		case len(m.Tags) == 0 && !referenced[m.Digest] && !isReferrer:
			keep(m.Digest, KeepReasonUntagged)
		case !isReferrer && in.GracePeriod > 0 && (m.PushedAt.IsZero() || in.Now.Sub(m.PushedAt) < in.GracePeriod):
			keep(m.Digest, KeepReasonGrace)
		}
		for _, tag := range m.Tags {
			if cosignTagPattern.MatchString(tag) {
				continue
			}
			base := childBaseTag(tag, parentTags[m.Digest])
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
			if subject, ok := subjects[m.Digest]; ok {
				if _, ok := kept[subject]; ok {
					if keep(m.Digest, KeepReasonSubject) {
						changed = true
					}
				}
			}
		}
		for digest, subject := range subjects {
			if _, ok := kept[digest]; !ok {
				continue
			}
			if _, ok := byDigest[subject]; ok && keep(subject, KeepReasonReferrer) {
				changed = true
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
		if subject, ok := subjects[m.Digest]; ok {
			parents[subject] = append(parents[subject], m.Digest)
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
			batch = append(batch, Deletion{Digest: digest, Tags: byDigest[digest].Tags, After: parents[digest]})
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

	return decision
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

func subjectOf(m Manifest) string {
	if m.Subject != "" {
		return m.Subject
	}
	for _, tag := range m.Tags {
		if match := cosignTagPattern.FindStringSubmatch(tag); match != nil {
			return "sha256:" + match[1]
		}
	}
	return ""
}

// childBaseTag returns <parent> for a "<parent>--…" tag on a child of an index
// tagged <parent>; otherwise it returns the tag unchanged.
func childBaseTag(tag string, parents map[string]bool) string {
	for parent := range parents {
		if strings.HasPrefix(tag, parent+childTagSeparator) {
			return parent
		}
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
