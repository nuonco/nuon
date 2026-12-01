package service

import (
	"encoding/json"
	"net/http"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

func (s *GeneralInternalTestSuite) TestCreateSeedUser() {
	testCases := []struct {
		name           string
		expectedStatus int
		validateFunc   func(resp CreateSeedUserResponse)
	}{
		{
			name:           "creates seed user successfully",
			expectedStatus: http.StatusCreated,
			validateFunc: func(resp CreateSeedUserResponse) {
				assert.NotEmpty(s.T(), resp.APIToken, "api_token should not be empty")
			},
		},
		{
			name:           "idempotent - creates or returns existing seed user",
			expectedStatus: http.StatusCreated,
			validateFunc: func(resp CreateSeedUserResponse) {
				assert.NotEmpty(s.T(), resp.APIToken, "api_token should not be empty")
			},
		},
	}

	var seedAccountID string
	for _, tc := range testCases {
		s.Run(tc.name, func() {
			// Make request
			rr := s.makeRequest(http.MethodPost, "/v1/general/seed-user", map[string]interface{}{})

			if rr.Code != tc.expectedStatus {
				s.T().Logf("Status: %d, Body: %s", rr.Code, rr.Body.String())
			}
			require.Equal(s.T(), tc.expectedStatus, rr.Code)

			// Unmarshal response
			var resp CreateSeedUserResponse
			err := json.Unmarshal(rr.Body.Bytes(), &resp)
			require.NoError(s.T(), err)

			// Validate response
			if tc.validateFunc != nil {
				tc.validateFunc(resp)
			}
			require.NotEmpty(s.T(), resp.APIToken)
			var token app.Token
			require.NoError(s.T(), s.service.DB.Where(app.Token{Token: resp.APIToken}).First(&token).Error)
			var accounts []app.Account
			require.NoError(s.T(), s.service.DB.Where(app.Account{Email: "seed@nuon.co", Subject: "seed@nuon.co"}).Find(&accounts).Error)
			require.Len(s.T(), accounts, 1)
			require.Equal(s.T(), accounts[0].ID, token.AccountID)
			require.Equal(s.T(), accounts[0].ID, token.CreatedByID)
			require.Equal(s.T(), "seed", token.Issuer)
			if seedAccountID != "" {
				require.Equal(s.T(), seedAccountID, token.AccountID)
			}
			seedAccountID = token.AccountID
		})
	}
}
