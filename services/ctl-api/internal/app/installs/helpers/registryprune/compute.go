package registryprune

import (
	"sort"
	"time"
)

type Deploy struct {
	ID          string
	ComponentID string
	Tag         string
	Status      string
	CreatedAt   time.Time
	Live        bool
	InFlight    bool
	BuildFailed bool
}

type ComputeInput struct {
	Deploys      []Deploy
	RetainCounts map[string]int
	DefaultCount int
	LivePlans    []string
	GracePeriod  time.Duration
	Now          time.Time
}

const LegacyDeployTagPattern = `^dpl[0-9a-z]{23}$`

type TagSets struct {
	Owned []string
	Keep  []string
}

func Compute(in ComputeInput) TagSets {
	owned := map[string]bool{}
	keep := map[string]bool{}

	byComponent := map[string][]Deploy{}
	for _, d := range in.Deploys {
		protected := d.InFlight || d.Live || (in.GracePeriod > 0 && in.Now.Sub(d.CreatedAt) < in.GracePeriod)
		if protected && d.ID != "" {
			keep[d.ID] = true
		}
		if d.Tag == "" {
			continue
		}
		owned[d.Tag] = true
		byComponent[d.ComponentID] = append(byComponent[d.ComponentID], d)
		if protected {
			keep[d.Tag] = true
		}
	}

	for componentID, deploys := range byComponent {
		sort.SliceStable(deploys, func(i, j int) bool {
			return deploys[i].CreatedAt.After(deploys[j].CreatedAt)
		})
		k, ok := in.RetainCounts[componentID]
		if !ok {
			k = in.DefaultCount
		}
		seen := map[string]bool{}
		for _, d := range deploys {
			if len(seen) >= k {
				break
			}
			if d.BuildFailed || seen[d.Tag] {
				continue
			}
			seen[d.Tag] = true
			keep[d.Tag] = true
			if d.ID != "" {
				keep[d.ID] = true
			}
		}
	}

	var pending []string
	for tag := range owned {
		if !keep[tag] {
			pending = append(pending, tag)
		}
	}
	if len(pending) > 0 && len(in.LivePlans) > 0 {
		m := newMatcher(pending)
		found := make([]bool, len(pending))
		for _, plan := range in.LivePlans {
			m.mark(plan, found)
		}
		for i, tag := range pending {
			if found[i] {
				keep[tag] = true
			}
		}
	}

	return TagSets{Owned: sortedKeys(owned), Keep: sortedKeys(keep)}
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// matcher finds which of many tags occur in a text in one pass (Aho-Corasick),
// with the same results as calling strings.Contains for each tag.
type matcher struct {
	next []map[byte]int
	fail []int
	out  [][]int
}

func newMatcher(patterns []string) *matcher {
	m := &matcher{next: []map[byte]int{{}}, fail: []int{0}, out: [][]int{nil}}
	for i, p := range patterns {
		if p == "" {
			continue
		}
		node := 0
		for j := 0; j < len(p); j++ {
			child, ok := m.next[node][p[j]]
			if !ok {
				child = len(m.next)
				m.next = append(m.next, map[byte]int{})
				m.fail = append(m.fail, 0)
				m.out = append(m.out, nil)
				m.next[node][p[j]] = child
			}
			node = child
		}
		m.out[node] = append(m.out[node], i)
	}

	queue := make([]int, 0, len(m.next))
	for _, child := range m.next[0] {
		queue = append(queue, child)
	}
	for len(queue) > 0 {
		node := queue[0]
		queue = queue[1:]
		for c, child := range m.next[node] {
			f := m.fail[node]
			for f != 0 {
				if _, ok := m.next[f][c]; ok {
					break
				}
				f = m.fail[f]
			}
			if target, ok := m.next[f][c]; ok && target != child {
				m.fail[child] = target
			}
			m.out[child] = append(m.out[child], m.out[m.fail[child]]...)
			queue = append(queue, child)
		}
	}
	return m
}

func (m *matcher) mark(text string, found []bool) {
	node := 0
	for i := 0; i < len(text); i++ {
		c := text[i]
		for node != 0 {
			if _, ok := m.next[node][c]; ok {
				break
			}
			node = m.fail[node]
		}
		if child, ok := m.next[node][c]; ok {
			node = child
		}
		for _, idx := range m.out[node] {
			found[idx] = true
		}
	}
}
