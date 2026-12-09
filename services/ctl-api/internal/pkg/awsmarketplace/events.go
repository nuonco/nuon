package awsmarketplace

import (
	"encoding/json"
	"fmt"
)

const (
	EventSource                = "aws.agreement-marketplace"
	EventTypeAgreementCreated  = "Purchase Agreement Created - Proposer"
	EventTypeAgreementEnded    = "Purchase Agreement Ended - Proposer"
	AgreementIntentNew         = "NEW"
	PendingDeploymentParameter = `{"pending":true}`
)

type AgreementEvent struct {
	ID         string               `json:"id"`
	Source     string               `json:"source"`
	DetailType string               `json:"detail-type"`
	Detail     AgreementEventDetail `json:"detail"`
}

type AgreementEventDetail struct {
	Agreement struct {
		ID     string `json:"id"`
		Intent string `json:"intent"`
		Status string `json:"status"`
	} `json:"agreement"`
	Acceptor struct {
		AccountID string `json:"accountId"`
	} `json:"acceptor"`
	Proposer struct {
		AccountID string `json:"accountId"`
	} `json:"proposer"`
}

func ParseAgreementEvent(body []byte) (*AgreementEvent, error) {
	var event AgreementEvent
	if err := json.Unmarshal(body, &event); err != nil {
		return nil, fmt.Errorf("invalid event body: %w", err)
	}
	if event.Source != EventSource {
		return nil, fmt.Errorf("unexpected event source %q", event.Source)
	}
	if event.DetailType != EventTypeAgreementCreated && event.DetailType != EventTypeAgreementEnded {
		return nil, fmt.Errorf("unexpected event type %q", event.DetailType)
	}
	if event.Detail.Agreement.ID == "" {
		return nil, fmt.Errorf("event is missing the agreement id")
	}
	return &event, nil
}
