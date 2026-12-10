package client

import (
	stderrors "errors"
	"fmt"
	"strings"

	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/temporal"
)

const FetchHandlerLostErrType = "FETCH_STEPS_HANDLER_LOST"

func IsFetchHandlerLost(err error) bool {
	var appErr *temporal.ApplicationError
	return stderrors.As(err, &appErr) && appErr.Type() == FetchHandlerLostErrType
}

func handlerClosed(err error) bool {
	if err == nil {
		return false
	}
	var appErr *temporal.ApplicationError
	if stderrors.As(err, &appErr) && appErr.Type() == "AcceptedUpdateCompletedWorkflow" {
		return true
	}
	msg := err.Error()
	return strings.Contains(msg, "aborted by closing workflow") ||
		strings.Contains(msg, "workflow execution already completed")
}

func handlerLost(err error) bool {
	if err == nil {
		return false
	}
	var notFound *serviceerror.NotFound
	if stderrors.As(err, &notFound) {
		return true
	}
	return handlerClosed(err)
}

func newHandlerLostError(updateName, queueSignalID, runID string, err error) error {
	msg := fmt.Sprintf("%s handler closed before serving signal %s: %s", updateName, queueSignalID, err)
	if runID != "" {
		msg = fmt.Sprintf("%s handler run %s closed before serving signal %s: %s", updateName, runID, queueSignalID, err)
	}
	return temporal.NewNonRetryableApplicationError(
		msg,
		FetchHandlerLostErrType,
		err,
	)
}

func handlerLostError(updateName, queueSignalID, runID string, err error) error {
	if !handlerLost(err) {
		return nil
	}
	return newHandlerLostError(updateName, queueSignalID, runID, err)
}
