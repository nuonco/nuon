package appconfiggraph

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"hegel.dev/go/hegel"
)

func TestLayers(t *testing.T) {
	for name, tc := range map[string]struct {
		ids  []string
		deps map[string][]string
		want [][]string
		err  bool
	}{
		"empty":                   {},
		"independent":             {ids: []string{"b", "a"}, deps: map[string][]string{"a": {}, "b": {}}, want: [][]string{{"b", "a"}}},
		"diamond":                 {ids: []string{"d", "c", "b", "a"}, deps: map[string][]string{"a": {}, "b": {"a"}, "c": {"a"}, "d": {"b", "c"}}, want: [][]string{{"a"}, {"c", "b"}, {"d"}}},
		"longest path":            {ids: []string{"a", "b", "c"}, deps: map[string][]string{"a": {}, "b": {"a"}, "c": {"a", "b"}}, want: [][]string{{"a"}, {"b"}, {"c"}}},
		"out of batch dependency": {ids: []string{"b"}, deps: map[string][]string{"a": {}, "b": {"a"}}, want: [][]string{{"b"}}},
		"cycle":                   {ids: []string{"a", "b"}, deps: map[string][]string{"a": {"b"}, "b": {"a"}}, err: true},
		"self cycle":              {ids: []string{"a"}, deps: map[string][]string{"a": {"a"}}, err: true},
		"missing":                 {ids: []string{"a"}, err: true},
		"duplicate":               {ids: []string{"a", "a"}, deps: map[string][]string{"a": {}}, err: true},
	} {
		t.Run(name, func(t *testing.T) {
			g := &Graph{depEdges: make(map[string]map[string]struct{})}
			for id, deps := range tc.deps {
				g.depEdges[id] = make(map[string]struct{})
				for _, dep := range deps {
					g.depEdges[id][dep] = struct{}{}
				}
			}
			got, err := g.Layers(tc.ids)
			if tc.err {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestLayerProperties(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		n := hegel.Draw(ht, hegel.Integers(1, 30))
		g := &Graph{depEdges: make(map[string]map[string]struct{}, n)}
		ids := make([]string, n)
		for i := range n {
			ids[i] = fmt.Sprintf("component-%d", i)
			g.depEdges[ids[i]] = make(map[string]struct{})
			for j := 0; j < i; j++ {
				if hegel.Draw(ht, hegel.Integers(0, 4)) == 0 {
					g.depEdges[ids[i]][ids[j]] = struct{}{}
				}
			}
		}
		for i := n - 1; i > 0; i-- {
			j := hegel.Draw(ht, hegel.Integers(0, i))
			ids[i], ids[j] = ids[j], ids[i]
		}
		layers, err := g.Layers(ids)
		if err != nil {
			ht.Fatalf("acyclic graph rejected: %v", err)
		}
		depths := make(map[string]int, n)
		for depth, layer := range layers {
			for _, id := range layer {
				if _, exists := depths[id]; exists {
					ht.Fatalf("component %s scheduled twice", id)
				}
				depths[id] = depth
			}
		}
		if len(depths) != n {
			ht.Fatalf("scheduled %d of %d components", len(depths), n)
		}
		for id, deps := range g.depEdges {
			want := 0
			for dep := range deps {
				if depths[dep] >= depths[id] {
					ht.Fatalf("%s scheduled before dependency %s completed", id, dep)
				}
				want = max(want, depths[dep]+1)
			}
			if depths[id] != want {
				ht.Fatalf("%s depth %d != longest-path depth %d", id, depths[id], want)
			}
		}
	}, hegel.WithTestCases(200))
}
