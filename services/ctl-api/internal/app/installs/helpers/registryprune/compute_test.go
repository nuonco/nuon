package registryprune

import (
	"math/rand"
	"sort"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

var now = time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC)

func daysAgo(n int) time.Time { return now.Add(-time.Duration(n) * 24 * time.Hour) }

func TestCompute(t *testing.T) {
	tests := map[string]struct {
		input     ComputeInput
		wantOwned []string
		wantKeep  []string
	}{
		"keeps the newest K distinct tags per component": {
			input: ComputeInput{
				Deploys: []Deploy{
					{ID: "d1", ComponentID: "api", Tag: "img-api-1", CreatedAt: daysAgo(90)},
					{ID: "d2", ComponentID: "api", Tag: "img-api-2", CreatedAt: daysAgo(80)},
					{ID: "d3", ComponentID: "api", Tag: "img-api-2", CreatedAt: daysAgo(70)},
					{ID: "d4", ComponentID: "api", Tag: "img-api-3", CreatedAt: daysAgo(60)},
				},
				DefaultCount: 2,
			},
			wantOwned: []string{"img-api-1", "img-api-2", "img-api-3"},
			wantKeep:  []string{"d3", "d4", "img-api-2", "img-api-3"},
		},
		"component override beats default": {
			input: ComputeInput{
				Deploys: []Deploy{
					{ID: "d1", ComponentID: "temporal", Tag: "img-temporal-1", CreatedAt: daysAgo(400)},
					{ID: "d2", ComponentID: "temporal", Tag: "img-temporal-2", CreatedAt: daysAgo(300)},
				},
				RetainCounts: map[string]int{"temporal": 10},
				DefaultCount: 1,
			},
			wantOwned: []string{"img-temporal-1", "img-temporal-2"},
			wantKeep:  []string{"d1", "d2", "img-temporal-1", "img-temporal-2"},
		},
		"pinned version referenced by a live helm plan is kept past K": {
			input: ComputeInput{
				Deploys: []Deploy{
					{ID: "d1", ComponentID: "img-api", Tag: "img-nuon-ctl-api-0.19.1271", CreatedAt: daysAgo(200)},
					{ID: "d2", ComponentID: "img-api", Tag: "img-nuon-ctl-api-0.19.1280", CreatedAt: daysAgo(100)},
					{ID: "d3", ComponentID: "img-api", Tag: "img-nuon-ctl-api-0.19.1298", CreatedAt: daysAgo(90)},
				},
				DefaultCount: 1,
				LivePlans:    []string{`{"values":{"image":{"tag":"img-nuon-ctl-api-0.19.1271"}}}`},
			},
			wantOwned: []string{"img-nuon-ctl-api-0.19.1271", "img-nuon-ctl-api-0.19.1280", "img-nuon-ctl-api-0.19.1298"},
			wantKeep:  []string{"d3", "img-nuon-ctl-api-0.19.1271", "img-nuon-ctl-api-0.19.1298"},
		},
		"live, in-flight and recent deploys are kept with their legacy deploy tags": {
			input: ComputeInput{
				Deploys: []Deploy{
					{ID: "live", ComponentID: "a", Tag: "bld-live", CreatedAt: daysAgo(500), Live: true},
					{ID: "pending", ComponentID: "a", Tag: "bld-pending", CreatedAt: daysAgo(400), InFlight: true},
					{ID: "recent", ComponentID: "a", Tag: "bld-recent", CreatedAt: daysAgo(3)},
					{ID: "stale", ComponentID: "a", Tag: "bld-stale", CreatedAt: daysAgo(300)},
				},
				DefaultCount: 1,
				GracePeriod:  30 * 24 * time.Hour,
			},
			wantOwned: []string{"bld-live", "bld-pending", "bld-recent", "bld-stale"},
			wantKeep:  []string{"bld-live", "bld-pending", "bld-recent", "live", "pending", "recent"},
		},
		"rolled forward but never deployed still counts toward K": {
			input: ComputeInput{
				Deploys: []Deploy{
					{ID: "d1", ComponentID: "api", Tag: "img-api-good", CreatedAt: daysAgo(60), Live: true},
					{ID: "d2", ComponentID: "api", Tag: "img-api-broken", CreatedAt: daysAgo(50)},
				},
				DefaultCount: 1,
			},
			wantOwned: []string{"img-api-broken", "img-api-good"},
			wantKeep:  []string{"d1", "d2", "img-api-broken", "img-api-good"},
		},
		"retained deploys keep their legacy deploy tags": {
			input: ComputeInput{
				Deploys: []Deploy{
					{ID: "dplold", ComponentID: "api", Tag: "bld1", CreatedAt: daysAgo(300)},
					{ID: "dplmid", ComponentID: "api", Tag: "bld2", CreatedAt: daysAgo(200)},
					{ID: "dplnew", ComponentID: "api", Tag: "bld3", CreatedAt: daysAgo(100), Live: true},
				},
				DefaultCount: 2,
			},
			wantOwned: []string{"bld1", "bld2", "bld3"},
			wantKeep:  []string{"bld2", "bld3", "dplmid", "dplnew"},
		},
		"failed builds do not count toward K": {
			input: ComputeInput{
				Deploys: []Deploy{
					{ID: "d1", ComponentID: "api", Tag: "img-api-1", CreatedAt: daysAgo(90)},
					{ID: "d2", ComponentID: "api", Tag: "img-api-2", CreatedAt: daysAgo(80)},
					{ID: "d3", ComponentID: "api", Tag: "img-api-3", CreatedAt: daysAgo(70), NoImage: true},
					{ID: "d4", ComponentID: "api", Tag: "img-api-4", CreatedAt: daysAgo(60), NoImage: true},
				},
				DefaultCount: 2,
			},
			wantOwned: []string{"img-api-1", "img-api-2", "img-api-3", "img-api-4"},
			wantKeep:  []string{"d1", "d2", "img-api-1", "img-api-2"},
		},
		"failed build is still kept while live or in flight": {
			input: ComputeInput{
				Deploys: []Deploy{
					{ID: "d1", ComponentID: "api", Tag: "img-api-1", CreatedAt: daysAgo(90)},
					{ID: "d2", ComponentID: "api", Tag: "img-api-2", CreatedAt: daysAgo(60), NoImage: true, InFlight: true},
				},
				DefaultCount: 1,
			},
			wantOwned: []string{"img-api-1", "img-api-2"},
			wantKeep:  []string{"d1", "d2", "img-api-1", "img-api-2"},
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			in := tc.input
			in.Now = now
			got := Compute(in)
			wantOwned := append([]string{}, tc.wantOwned...)
			for _, d := range in.Deploys {
				wantOwned = append(wantOwned, d.ID)
			}
			sort.Strings(wantOwned)
			assert.Equal(t, wantOwned, got.Owned)
			assert.Equal(t, tc.wantKeep, got.Keep)
		})
	}
}

func TestMatcherMatchesWholeTags(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	randString := func(n int) string {
		b := make([]byte, n)
		for i := range b {
			b[i] = "ab-."[rng.Intn(4)]
		}
		return string(b)
	}
	for round := 0; round < 500; round++ {
		patterns := make([]string, 1+rng.Intn(20))
		for i := range patterns {
			patterns[i] = randString(1 + rng.Intn(6))
		}
		texts := []string{randString(rng.Intn(80)), randString(rng.Intn(80))}

		found := make([]bool, len(patterns))
		m := newMatcher(patterns)
		for _, text := range texts {
			m.mark(text, found)
		}
		for i, p := range patterns {
			want := containsToken(texts[0], p) || containsToken(texts[1], p)
			assert.Equal(t, want, found[i], "pattern %q in %q", p, texts)
		}
	}
}

func containsToken(text, p string) bool {
	for i := 0; i+len(p) <= len(text); i++ {
		if text[i:i+len(p)] == p && tokenAt(text, i, i+len(p)) {
			return true
		}
	}
	return false
}

func TestMatcherTagBoundaries(t *testing.T) {
	tests := map[string]struct {
		tag, text string
		want      bool
	}{
		"helm tag value":       {"1.0", `{"image":{"tag":"1.0"}}`, true},
		"image ref":            {"1.0", "us-docker.pkg.dev/p/r/api:1.0", true},
		"child tag":            {"img-api-1.0", "host/inst:img-api-1.0--linux-amd64", true},
		"longer version":       {"1.0", `"tag":"1.0.3"`, false},
		"prefixed version":     {"1.0", `"tag":"v1.0"`, false},
		"inside another tag":   {"1.0", "host/inst:img-api-1.0", false},
		"word inside a word":   {"latest", "notlatest", false},
		"followed by suffix":   {"1.0", `"tag":"1.0_rc"`, false},
		"prefixed shared repo": {"img-api-1.0", `"tag":"img-api-1.0"`, true},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			found := make([]bool, 1)
			newMatcher([]string{tc.tag}).mark(tc.text, found)
			assert.Equal(t, tc.want, found[0])
		})
	}
}

func TestComputeByImage(t *testing.T) {
	now := time.Now()
	old := now.Add(-90 * 24 * time.Hour)
	got := ComputeByImage(ComputeInput{
		Deploys: []Deploy{
			{ID: "dplapi1", ComponentID: "api", Tag: "1.0", CreatedAt: old.Add(time.Hour)},
			{ID: "dplapi2", ComponentID: "api", Tag: "2.0", CreatedAt: old.Add(2 * time.Hour), Live: true},
			{ID: "dplweb1", ComponentID: "web", Tag: "1.0", CreatedAt: old.Add(3 * time.Hour), Live: true},
		},
		DefaultCount: 1,
		Now:          now,
	}, map[string]string{"api": "api", "web": "web"})

	assert.Equal(t, []string{"1.0", "2.0", "dplapi1", "dplapi2"}, got["api"].Owned)
	assert.Equal(t, []string{"2.0", "dplapi2"}, got["api"].Keep, "web keeping 1.0 does not keep api's 1.0")
	assert.Equal(t, []string{"1.0", "dplweb1"}, got["web"].Keep)
}
