package state

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
)

type OutputValue struct {
	Present     bool   `json:"present"`
	Value       any    `json:"value"`
	Sensitive   *bool  `json:"sensitive,omitempty"`
	ValueDigest string `json:"value_digest,omitempty"`
}

func LookupOutput(values map[string]any, path string) OutputValue {
	var value any = values
	for key := range strings.SplitSeq(path, ".") {
		object, ok := value.(map[string]any)
		if !ok {
			return OutputValue{}
		}
		value, ok = object[key]
		if !ok {
			return OutputValue{}
		}
	}
	return OutputValue{Present: true, Value: value}
}

func (v OutputValue) Equal(other OutputValue) bool {
	left, leftErr := v.valueDigest()
	right, rightErr := other.valueDigest()
	return leftErr == nil && rightErr == nil && v.Present == other.Present && left == right
}

func (v *OutputValue) Redact() error {
	if v.Sensitive != nil && !*v.Sensitive {
		return nil
	}
	digest, err := v.valueDigest()
	if err != nil {
		return err
	}
	v.ValueDigest, v.Value = digest, nil
	return nil
}

func (v OutputValue) valueDigest() (string, error) {
	if v.ValueDigest != "" {
		return v.ValueDigest, nil
	}
	data, err := json.Marshal(v.Value)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}
