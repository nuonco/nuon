package permissions

import (
	"fmt"
	"slices"
)

type PermissionID string

const (
	LegacyOrgRead             PermissionID = "org.read"
	LegacyOrgWrite            PermissionID = "org.write"
	LegacyAppRead             PermissionID = "app.read"
	LegacyAppWrite            PermissionID = "app.write"
	LegacyAppDelete           PermissionID = "app.delete"
	LegacyInstallRead         PermissionID = "install.read"
	LegacyInstallWrite        PermissionID = "install.write"
	LegacyInstallDelete       PermissionID = "install.delete"
	LegacyRunnerRead          PermissionID = "runner.read"
	LegacyRunnerConfigRead    PermissionID = "runner.config.read"
	LegacyRunnerWrite         PermissionID = "runner.write"
	LegacyRunnerJobRead       PermissionID = "runner_job.read"
	LegacyRunnerJobConfigRead PermissionID = "runner_job.config.read"
	LegacyRunnerJobClaim      PermissionID = "runner_job.claim"
	LegacyRunnerJobWrite      PermissionID = "runner_job.write"
	LegacyTelemetryRead       PermissionID = "telemetry.read"
	LegacyTelemetryConfigRead PermissionID = "telemetry.config.read"
	LegacyTelemetryIssue      PermissionID = "telemetry.issue"
	LegacyTelemetryWrite      PermissionID = "telemetry.write"
	LegacyTelemetryAll        PermissionID = "telemetry.all"
	LegacyInstallAll          PermissionID = "install.all"
	LegacyRunnerJobAll        PermissionID = "runner_job.all"
	LegacyStackAll            PermissionID = "stack.all"
	LegacyPhoneHomeCreate     PermissionID = "phone_home.create"
	LegacyLogStreamRead       PermissionID = "log_stream.read"
	LegacyLogStreamCreate     PermissionID = "log_stream.create"
	LegacyLogStreamWrite      PermissionID = "log_stream.write"
	LegacyStackRead           PermissionID = "stack.read"
	LegacyStackReport         PermissionID = "stack.report"
	LegacyExecutionStateRead  PermissionID = "execution_state.read"
	LegacyExecutionStateWrite PermissionID = "execution_state.write"
	LegacyEventSubmit         PermissionID = "event.submit"
	LegacyNotificationRead    PermissionID = "notification.read"
	LegacyNotificationWrite   PermissionID = "notification.write"
	LegacyNotificationDeliver PermissionID = "notification.deliver"
	LegacyOperationExecute    PermissionID = "operation.execute"
)

func ParsePermissionID(value string) (PermissionID, error) {
	p := PermissionID(value)
	switch p {
	case LegacyOrgRead, LegacyOrgWrite,
		LegacyAppRead, LegacyAppWrite, LegacyAppDelete,
		LegacyInstallRead, LegacyInstallWrite, LegacyInstallDelete, LegacyInstallAll,
		LegacyRunnerRead, LegacyRunnerConfigRead, LegacyRunnerWrite,
		LegacyRunnerJobRead, LegacyRunnerJobConfigRead, LegacyRunnerJobClaim, LegacyRunnerJobWrite, LegacyRunnerJobAll,
		LegacyTelemetryRead, LegacyTelemetryConfigRead, LegacyTelemetryIssue, LegacyTelemetryWrite, LegacyTelemetryAll,
		LegacyStackRead, LegacyStackReport, LegacyStackAll, LegacyPhoneHomeCreate,
		LegacyLogStreamRead, LegacyLogStreamCreate, LegacyLogStreamWrite,
		LegacyExecutionStateRead, LegacyExecutionStateWrite, LegacyEventSubmit,
		LegacyNotificationRead, LegacyNotificationWrite, LegacyNotificationDeliver, LegacyOperationExecute:
		return p, nil
	default:
		return "", fmt.Errorf("invalid permission ID %q", value)
	}
}

type PermissionSet map[PermissionID]struct{}

func NewPermissionSet(values ...PermissionID) (PermissionSet, error) {
	set := make(PermissionSet, len(values))
	for _, value := range values {
		if _, err := ParsePermissionID(string(value)); err != nil {
			return nil, err
		}
		set[value] = struct{}{}
	}
	return set, nil
}

func (s PermissionSet) Values() []PermissionID {
	values := make([]PermissionID, 0, len(s))
	for value := range s {
		values = append(values, value)
	}
	slices.Sort(values)
	return values
}
