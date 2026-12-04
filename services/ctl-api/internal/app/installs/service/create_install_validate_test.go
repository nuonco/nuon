package service

import (
	"testing"

	"github.com/go-playground/validator/v10"
	"github.com/stretchr/testify/assert"

	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
)

func TestCreateInstallRequestValidate_AWSRegion(t *testing.T) {
	tests := map[string]struct {
		account *helpers.CreateInstallAWSAccountParams
		wantErr bool
	}{
		"no aws account":             {account: nil},
		"region set":                 {account: &helpers.CreateInstallAWSAccountParams{Region: "us-west-2"}},
		"region and account set":     {account: &helpers.CreateInstallAWSAccountParams{Region: "us-west-2", AccountID: "123456789012"}},
		"account without region":     {account: &helpers.CreateInstallAWSAccountParams{AccountID: "123456789012"}},
		"neither region nor account": {account: &helpers.CreateInstallAWSAccountParams{}, wantErr: true},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			params := helpers.CreateInstallParams{Name: "acme", AWSAccount: tc.account}

			v2 := &CreateInstallV2Request{AppID: "app123", CreateInstallParams: params}
			v1 := &CreateInstallRequest{CreateInstallParams: params}
			for _, err := range []error{v2.Validate(validator.New()), v1.Validate(validator.New())} {
				if tc.wantErr {
					assert.Error(t, err)
				} else {
					assert.NoError(t, err)
				}
			}
		})
	}
}
