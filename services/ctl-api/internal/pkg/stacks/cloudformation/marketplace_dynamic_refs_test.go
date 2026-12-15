package cloudformation

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	pkgappbundle "github.com/nuonco/nuon/pkg/appbundle"
)

func TestExtractDynamicReferences(t *testing.T) {
	cases := map[string]struct {
		input string
		want  []string
	}{
		"empty": {
			input: "",
		},
		"plain string": {
			input: "arn:aws:s3:::acme-bucket",
		},
		"empty resolve": {
			input: "{{resolve:}}",
		},
		"unclosed": {
			input: "{{resolve:ssm:/p",
		},
		"unclosed sub placeholder": {
			input: "{{resolve:ssm:${Param",
		},
		"simple ssm": {
			input: "{{resolve:ssm:/nuon/p:1}}",
			want:  []string{"{{resolve:ssm:/nuon/p:1}}"},
		},
		"secretsmanager with sub param": {
			input: "{{resolve:secretsmanager:${NuonInstallSecretArn}:SecretString:install_id}}",
			want:  []string{"{{resolve:secretsmanager:${NuonInstallSecretArn}:SecretString:install_id}}"},
		},
		"sub param at end with triple brace": {
			input: "{{resolve:ssm:${ParamName}}}",
			want:  []string{"{{resolve:ssm:${ParamName}}}"},
		},
		"multiple in one string": {
			input: "https://{{resolve:ssm:${Host}}}/{{resolve:ssm-secure:/token:2}}",
			want:  []string{"{{resolve:ssm:${Host}}}", "{{resolve:ssm-secure:/token:2}}"},
		},
		"multiple trailing sub refs": {
			input: "{{resolve:ssm:${A}}}-{{resolve:ssm:${B}}}",
			want:  []string{"{{resolve:ssm:${A}}}", "{{resolve:ssm:${B}}}"},
		},
		"unclosed prefix before valid ref": {
			input: "{{resolve:ssm:bad and {{resolve:ssm:/ok}}",
			want:  []string{"{{resolve:ssm:/ok}}"},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, tc.want, extractDynamicReferences(tc.input))
		})
	}
}

func TestCountUniqueDynamicReferences(t *testing.T) {
	cases := map[string]struct {
		doc  map[string]any
		want int
	}{
		"deduplicates identical occurrences": {
			doc: map[string]any{
				"Resources": map[string]any{
					"A": map[string]any{"Properties": map[string]any{"V": "{{resolve:ssm:/p}}"}},
					"B": map[string]any{"Properties": map[string]any{"V": map[string]any{"Fn::Sub": "{{resolve:ssm:/p}}"}}},
					"C": map[string]any{"Properties": map[string]any{"V": "{{resolve:ssm:/p}} and {{resolve:ssm:/p}}"}},
				},
			},
			want: 1,
		},
		"counts distinct sub vars": {
			doc: map[string]any{
				"Resources": map[string]any{
					"A": map[string]any{"Properties": map[string]any{"V": map[string]any{"Fn::Sub": []any{"{{resolve:ssm:${K}}}", map[string]any{"K": "/one"}}}}},
					"B": map[string]any{"Properties": map[string]any{"V": map[string]any{"Fn::Sub": []any{"{{resolve:ssm:${K}}}", map[string]any{"K": "/two"}}}}},
				},
			},
			want: 2,
		},
		"deduplicates ref var against direct sub": {
			doc: map[string]any{
				"Resources": map[string]any{
					"A": map[string]any{"Properties": map[string]any{"V": map[string]any{"Fn::Sub": []any{"{{resolve:ssm:${K}}}", map[string]any{"K": map[string]any{"Ref": "ParamP"}}}}}},
					"B": map[string]any{"Properties": map[string]any{"V": map[string]any{"Fn::Sub": "{{resolve:ssm:${ParamP}}}"}}},
				},
			},
			want: 1,
		},
		"counts marketplace wrapped fn sub": {
			doc: map[string]any{
				"Resources": map[string]any{
					"A": map[string]any{"Properties": map[string]any{"V": map[string]any{"Fn::Sub": []any{
						"${MarketplaceInstallId}",
						map[string]any{"MarketplaceInstallId": map[string]any{"Fn::Sub": "{{resolve:secretsmanager:${NuonInstallSecretArn}:SecretString:install_id}}"}},
					}}}},
					"B": map[string]any{"Properties": map[string]any{"V": map[string]any{"Fn::Sub": []any{
						"${MarketplaceInstallId}",
						map[string]any{"MarketplaceInstallId": map[string]any{"Fn::Sub": "{{resolve:secretsmanager:${NuonInstallSecretArn}:SecretString:install_id}}"}},
					}}}},
				},
			},
			want: 1,
		},
		"preserves escaped sub placeholder": {
			doc: map[string]any{
				"Resources": map[string]any{
					"A": map[string]any{"Properties": map[string]any{"V": map[string]any{"Fn::Sub": []any{"{{resolve:ssm:${!Literal}}}", map[string]any{"Literal": "/other"}}}}},
					"B": map[string]any{"Properties": map[string]any{"V": "{{resolve:ssm:/other}}"}},
				},
			},
			want: 2,
		},
		"scans all sections and map keys": {
			doc: map[string]any{
				"Parameters": map[string]any{"P": map[string]any{"Default": "{{resolve:ssm:/p1:1}}"}},
				"Metadata":   map[string]any{"{{resolve:ssm:/p2}}": "{{resolve:ssm:/p3}}"},
				"Outputs":    map[string]any{"O": map[string]any{"Value": "{{resolve:ssm:/p4}}"}},
			},
			want: 4,
		},
		"counts fn join references": {
			doc: map[string]any{
				"Resources": map[string]any{
					"A": map[string]any{"Properties": map[string]any{"V": map[string]any{"Fn::Join": []any{"", []any{"{{resolve:secretsmanager:", map[string]any{"Ref": "SecretA"}, "}}"}}}}},
					"B": map[string]any{"Properties": map[string]any{"V": map[string]any{"Fn::Join": []any{"", []any{"{{resolve:secretsmanager:", map[string]any{"Ref": "SecretB"}, "}}"}}}}},
				},
			},
			want: 2,
		},
		"deduplicates fn join with same ref": {
			doc: map[string]any{
				"Resources": map[string]any{
					"A": map[string]any{"Properties": map[string]any{"V": map[string]any{"Fn::Join": []any{"", []any{"{{resolve:secretsmanager:", map[string]any{"Ref": "Secret"}, "}}"}}}}},
					"B": map[string]any{"Properties": map[string]any{"V": map[string]any{"Fn::Join": []any{"", []any{"{{resolve:secretsmanager:", map[string]any{"Ref": "Secret"}, "}}"}}}}},
				},
			},
			want: 1,
		},
		"counts fn join with delimiter and literal parts": {
			doc: map[string]any{
				"Resources": map[string]any{
					"A": map[string]any{"Properties": map[string]any{"V": map[string]any{"Fn::Join": []any{":", []any{"{{resolve:ssm", "/p}}"}}}}},
					"B": map[string]any{"Properties": map[string]any{"V": "{{resolve:ssm:/p}}"}},
				},
			},
			want: 1,
		},
		"counts nested fn join": {
			doc: map[string]any{
				"Resources": map[string]any{
					"A": map[string]any{"Properties": map[string]any{"V": map[string]any{"Fn::Join": []any{"", []any{
						"{{resolve:ssm:",
						map[string]any{"Fn::Join": []any{"/", []any{"", "p", map[string]any{"Ref": "Env"}}}},
						"}}",
					}}}}},
				},
			},
			want: 1,
		},
		"counts references inside fn join parts": {
			doc: map[string]any{
				"Resources": map[string]any{
					"A": map[string]any{"Properties": map[string]any{"V": map[string]any{"Fn::Join": []any{"", []any{
						"prefix-",
						map[string]any{"Fn::Sub": "{{resolve:ssm:/inner}}"},
					}}}}},
				},
			},
			want: 1,
		},
		"ignores unreferenced sub vars": {
			doc: map[string]any{
				"Resources": map[string]any{
					"A": map[string]any{"Properties": map[string]any{"V": map[string]any{"Fn::Sub": []any{"${Used}", map[string]any{
						"Used":   "plain",
						"Unused": "{{resolve:ssm:/unused}}",
					}}}}},
				},
			},
			want: 0,
		},
		"counts referenced sub var with nested intrinsic": {
			doc: map[string]any{
				"Resources": map[string]any{
					"A": map[string]any{"Properties": map[string]any{"V": map[string]any{"Fn::Sub": []any{"x-${Used}", map[string]any{
						"Used":   map[string]any{"Fn::Sub": "{{resolve:ssm:/used}}"},
						"Unused": map[string]any{"Fn::Sub": "{{resolve:ssm:/unused}}"},
					}}}}},
				},
			},
			want: 1,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, tc.want, countUniqueDynamicReferences(tc.doc))
		})
	}
}

func TestToMarketplaceTemplateDynamicReferenceLimit(t *testing.T) {
	const installSentinel = "mpinstall0000000000000000a"

	buildTemplate := func(inputCount, preexistingRefs, repeatedInstallProps int) ([]byte, []MarketplaceIdentity) {
		tags := make([]any, 0, inputCount+preexistingRefs+repeatedInstallProps)
		identities := []MarketplaceIdentity{
			{Sentinel: installSentinel, SecretKey: "install_id"},
		}
		for i := 0; i < inputCount; i++ {
			name := fmt.Sprintf("in_%02d", i)
			sentinel := pkgappbundle.InputPlaceholder(name)
			identities = append(identities, MarketplaceIdentity{
				Sentinel:  sentinel,
				SecretKey: MarketplaceInputSecretKey(name),
			})
			tags = append(tags, map[string]any{"Key": name, "Value": sentinel})
		}
		for i := 0; i < preexistingRefs; i++ {
			tags = append(tags, map[string]any{
				"Key":   fmt.Sprintf("pre_%02d", i),
				"Value": map[string]any{"Fn::Sub": fmt.Sprintf("{{resolve:ssm:/acme/p-%02d}}", i)},
			})
		}
		for i := 0; i < repeatedInstallProps; i++ {
			tags = append(tags, map[string]any{
				"Key":   fmt.Sprintf("rep_%02d", i),
				"Value": installSentinel + fmt.Sprintf("-%02d", i),
			})
		}

		tpl := map[string]any{
			"AWSTemplateFormatVersion": "2010-09-09",
			"Resources": map[string]any{
				"PhoneHomeFunction": phoneHomeFixture(installSentinel),
				"Bucket": map[string]any{
					"Type": "AWS::S3::Bucket",
					"Properties": map[string]any{
						"BucketName": "acme-" + installSentinel,
						"Tags":       tags,
					},
				},
			},
		}
		raw, err := json.Marshal(tpl)
		require.NoError(t, err)
		return raw, identities
	}

	t.Run("allows 60 unique dynamic references", func(t *testing.T) {
		raw, identities := buildTemplate(59, 0, 5)
		_, err := ToMarketplaceTemplate(raw, identities, nil)
		require.NoError(t, err)
	})

	t.Run("allows over 60 occurrences of one unique reference", func(t *testing.T) {
		raw, identities := buildTemplate(0, 0, 70)
		_, err := ToMarketplaceTemplate(raw, identities, nil)
		require.NoError(t, err)
	})

	t.Run("rejects 61 unique dynamic references from identities", func(t *testing.T) {
		raw, identities := buildTemplate(60, 0, 0)
		_, err := ToMarketplaceTemplate(raw, identities, nil)
		require.ErrorContains(t, err, "61")
		require.ErrorContains(t, err, "60")
	})

	t.Run("rejects 61 unique dynamic references including pre-existing Fn::Sub", func(t *testing.T) {
		raw, identities := buildTemplate(0, 60, 0)
		_, err := ToMarketplaceTemplate(raw, identities, nil)
		require.ErrorContains(t, err, "61")
		require.ErrorContains(t, err, "60")
	})

	t.Run("counts final compiled template after custom resource rewrite", func(t *testing.T) {
		const phoneHomeSentinel = "mpphonehome00000000000000a"
		tags := make([]any, 0, 59)
		identities := []MarketplaceIdentity{
			{Sentinel: installSentinel, SecretKey: "install_id"},
			{Sentinel: phoneHomeSentinel, SecretKey: "phone_home_id"},
		}
		for i := 0; i < 59; i++ {
			name := fmt.Sprintf("in_%02d", i)
			sentinel := pkgappbundle.InputPlaceholder(name)
			identities = append(identities, MarketplaceIdentity{
				Sentinel:  sentinel,
				SecretKey: MarketplaceInputSecretKey(name),
			})
			tags = append(tags, map[string]any{"Key": name, "Value": sentinel})
		}

		tpl := map[string]any{
			"AWSTemplateFormatVersion": "2010-09-09",
			"Resources": map[string]any{
				"PhoneHomeRole": map[string]any{
					"Type": "AWS::IAM::Role",
					"Properties": map[string]any{
						"RoleName": installSentinel + "-phone-home",
						"AssumeRolePolicyDocument": map[string]any{
							"Version":   "2012-10-17",
							"Statement": []any{},
						},
					},
				},
				"RunnerPhoneHome": map[string]any{
					"Type": "AWS::Lambda::Function",
					"Properties": map[string]any{
						"Role": map[string]any{"Fn::GetAtt": []any{"PhoneHomeRole", "Arn"}},
					},
				},
				"PhoneHomeProps": map[string]any{
					"Type": "Custom::PhoneHome",
					"Properties": map[string]any{
						"ServiceToken":  map[string]any{"Fn::GetAtt": []any{"RunnerPhoneHome", "Arn"}},
						"url":           "https://api.example.com/v1/installs/" + installSentinel + "/phone-home/ph",
						"phone_home_id": phoneHomeSentinel,
					},
				},
				"Bucket": map[string]any{
					"Type": "AWS::S3::Bucket",
					"Properties": map[string]any{
						"BucketName": "acme-" + installSentinel,
						"Tags":       tags,
					},
				},
			},
		}
		raw, err := json.Marshal(tpl)
		require.NoError(t, err)

		out, err := ToMarketplaceTemplate(raw, identities, nil)
		require.NoError(t, err)

		var got map[string]any
		require.NoError(t, json.Unmarshal(out, &got))
		require.Equal(t, 60, countUniqueDynamicReferences(got))
	})
}
