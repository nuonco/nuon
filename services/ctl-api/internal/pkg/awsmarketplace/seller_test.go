package awsmarketplace

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestVerifySubscription(t *testing.T) {
	active := &Agreement{ID: "agmt-1", Status: "ACTIVE", AcceptorAccountID: "111122223333", ResourceIDs: []string{"prod-a"}}

	require.NoError(t, VerifySubscription(active, "111122223333", "prod-a"))

	cases := map[string]struct {
		agreement *Agreement
		account   string
		product   string
	}{
		"nil agreement":    {nil, "111122223333", "prod-a"},
		"other account":    {active, "444455556666", "prod-a"},
		"other product":    {active, "111122223333", "prod-b"},
		"cancelled":        {&Agreement{Status: "CANCELLED", AcceptorAccountID: "111122223333", ResourceIDs: []string{"prod-a"}}, "111122223333", "prod-a"},
		"empty account id": {&Agreement{Status: "ACTIVE", ResourceIDs: []string{"prod-a"}}, "", "prod-a"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			require.ErrorIs(t, VerifySubscription(tc.agreement, tc.account, tc.product), ErrAgreementRejected)
		})
	}
}

func TestVerifySubscriptionEnded(t *testing.T) {
	ended := &Agreement{Status: "CANCELLED", AcceptorAccountID: "111122223333", ResourceIDs: []string{"prod-a"}}

	require.ErrorIs(t, VerifySubscription(ended, "111122223333", "prod-a"), ErrAgreementEnded)
	require.NotErrorIs(t, VerifySubscription(ended, "444455556666", "prod-a"), ErrAgreementEnded)
	require.NotErrorIs(t, VerifySubscription(ended, "111122223333", "prod-b"), ErrAgreementEnded)
}

func TestNames(t *testing.T) {
	require.Equal(t, "bz2z7ytq", AgreementSuffix("agmt-bkz289d96ssz520zlp446Bz2z7ytq"))
	require.Equal(t, "abc", AgreementSuffix("agmt-abc"))
	require.Equal(t, "nuon-install-446tcq7x", StackName("agmt-bkz289d96ssz520zlp446tcq7x"))
	require.Equal(t, "mp-111122223333-446tcq7x", InstallName("111122223333", "agmt-bkz289d96ssz520zlp446tcq7x"))
	require.Equal(t, "https://us-east-1.console.aws.amazon.com/marketplace/subscriptions/prod-a/launch?agreementId=agmt-1", LaunchURL("prod-a", "agmt-1"))
	require.Equal(t, "https://aws.amazon.com/marketplace/procurement?productId=prod-a", SubscribeURL("prod-a"))
}

func TestIsEndedStatus(t *testing.T) {
	for _, s := range []string{"CANCELLED", "EXPIRED", "TERMINATED", "cancelled"} {
		require.True(t, IsEndedStatus(s), s)
	}
	for _, s := range []string{"ACTIVE", "RENEWED", "REPLACED", "ROLLED_BACK", ""} {
		require.False(t, IsEndedStatus(s), s)
	}
}

func TestParseAgreementEvent(t *testing.T) {
	event, err := ParseAgreementEvent([]byte(`{"version":"0","id":"evt-1","detail-type":"Purchase Agreement Created - Proposer","source":"aws.agreement-marketplace","detail":{"agreement":{"id":"agmt-1","intent":"NEW","status":"ACTIVE"},"acceptor":{"accountId":"111122223333"},"proposer":{"accountId":"444455556666"}}}`))
	require.NoError(t, err)
	require.Equal(t, EventTypeAgreementCreated, event.DetailType)
	require.Equal(t, "agmt-1", event.Detail.Agreement.ID)
	require.Equal(t, AgreementIntentNew, event.Detail.Agreement.Intent)
	require.Equal(t, "111122223333", event.Detail.Acceptor.AccountID)

	for name, body := range map[string]string{
		"not json":      `nope`,
		"other source":  `{"source":"aws.ec2","detail-type":"Purchase Agreement Created - Proposer","detail":{"agreement":{"id":"agmt-1"}}}`,
		"other type":    `{"source":"aws.agreement-marketplace","detail-type":"Purchase Agreement Amended - Proposer","detail":{"agreement":{"id":"agmt-1"}}}`,
		"no agreement":  `{"source":"aws.agreement-marketplace","detail-type":"Purchase Agreement Ended - Proposer","detail":{}}`,
		"acceptor type": `{"source":"aws.agreement-marketplace","detail-type":"Purchase Agreement Created - Acceptor","detail":{"agreement":{"id":"agmt-1"}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseAgreementEvent([]byte(body))
			require.Error(t, err)
		})
	}
}
