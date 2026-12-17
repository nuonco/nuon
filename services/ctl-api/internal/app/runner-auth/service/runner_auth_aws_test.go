package service

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestExtractRunnerIDTag(t *testing.T) {
	tests := map[string]struct {
		tags    map[string]string
		wantKey string
		wantID  string
		wantOK  bool
	}{
		"default nuon.co tag": {
			tags:    map[string]string{"runner.nuon.co/id": "run123"},
			wantKey: "runner.nuon.co/id",
			wantID:  "run123",
			wantOK:  true,
		},
		"custom resource tag domain": {
			tags:    map[string]string{"runner.example.com/id": "run456"},
			wantKey: "runner.example.com/id",
			wantID:  "run456",
			wantOK:  true,
		},
		"prefers default tag when both present": {
			tags: map[string]string{
				"runner.nuon.co/id":     "run123",
				"runner.example.com/id": "run456",
			},
			wantKey: "runner.nuon.co/id",
			wantID:  "run123",
			wantOK:  true,
		},
		"rejects multiple custom domain tags": {
			tags: map[string]string{
				"runner.a.example.com/id": "run123",
				"runner.b.example.com/id": "run456",
			},
			wantOK: false,
		},
		"rejects empty domain": {
			tags:   map[string]string{"runner./id": "run123"},
			wantOK: false,
		},
		"rejects empty value": {
			tags:   map[string]string{"runner.example.com/id": ""},
			wantOK: false,
		},
		"rejects missing tag": {
			tags:   map[string]string{"Name": "runner"},
			wantOK: false,
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			key, id, ok := extractRunnerIDTag(tc.tags)
			assert.Equal(t, tc.wantOK, ok)
			assert.Equal(t, tc.wantKey, key)
			assert.Equal(t, tc.wantID, id)
		})
	}
}
