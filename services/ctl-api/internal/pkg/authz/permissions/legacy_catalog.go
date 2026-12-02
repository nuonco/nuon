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

var permissionTargets = map[PermissionID][]ResourceKind{
	LegacyOrgRead:             {KindOrg},
	LegacyOrgWrite:            {KindOrg},
	LegacyAppRead:             {KindApp, KindComponent, KindComponentBuild, KindComponentConfig},
	LegacyAppWrite:            {KindApp, KindOrg},
	LegacyAppDelete:           {KindApp},
	LegacyInstallRead:         {KindInstall},
	LegacyInstallWrite:        {KindInstall, KindApp},
	LegacyInstallDelete:       {KindInstall},
	LegacyRunnerRead:          {KindRunner},
	LegacyRunnerConfigRead:    {KindRunner},
	LegacyRunnerWrite:         {KindRunner},
	LegacyRunnerJobRead:       {KindRunnerJob},
	LegacyRunnerJobConfigRead: {KindRunnerJob},
	LegacyRunnerJobClaim:      {KindRunnerJob},
	LegacyRunnerJobWrite:      {KindRunnerJob},
	LegacyTelemetryRead:       {KindTelemetry},
	LegacyTelemetryConfigRead: {KindTelemetry},
	LegacyTelemetryIssue:      {KindTelemetry},
	LegacyTelemetryWrite:      {KindTelemetry},
	LegacyTelemetryAll:        {KindTelemetry},
	LegacyInstallAll:          {KindInstall},
	LegacyRunnerJobAll:        {KindRunnerJob},
	LegacyStackAll:            {KindStack},
	LegacyPhoneHomeCreate:     {KindPhoneHome},
	LegacyLogStreamRead:       {KindLogStream},
	LegacyLogStreamCreate:     {KindLogStream},
	LegacyLogStreamWrite:      {KindLogStream},
	LegacyStackRead:           {KindStack},
	LegacyStackReport:         {KindStack, KindPhoneHome},
	LegacyExecutionStateRead:  {KindExecutionState},
	LegacyExecutionStateWrite: {KindExecutionState},
	LegacyEventSubmit:         {KindEvent},
	LegacyNotificationRead:    {KindNotification},
	LegacyNotificationWrite:   {KindNotification},
	LegacyNotificationDeliver: {KindNotification},
	LegacyOperationExecute:    {KindOperation},
}

var permissionBundles = map[PermissionID][]PermissionID{
	LegacyTelemetryAll: {LegacyTelemetryRead, LegacyTelemetryConfigRead, LegacyTelemetryIssue, LegacyTelemetryWrite},
	LegacyInstallAll:   {LegacyInstallRead, LegacyInstallWrite, LegacyInstallDelete},
	LegacyRunnerJobAll: {LegacyRunnerJobRead, LegacyRunnerJobConfigRead, LegacyRunnerJobClaim, LegacyRunnerJobWrite},
	LegacyStackAll:     {LegacyStackRead, LegacyStackReport},
}

func ParsePermissionID(value string) (PermissionID, error) {
	p := PermissionID(value)
	if _, ok := permissionTargets[p]; !ok {
		return "", fmt.Errorf("invalid permission ID %q", value)
	}
	return p, nil
}

func (p PermissionID) AppliesTo(kind ResourceKind) bool {
	return slices.Contains(permissionTargets[p], kind)
}

type PermissionSet map[PermissionID]struct{}

func (s PermissionSet) permits(permission PermissionID, kind ResourceKind) bool {
	if _, ok := s[permission]; ok {
		return true
	}
	for bundle, members := range permissionBundles {
		if _, ok := s[bundle]; ok && bundle.AppliesTo(kind) && slices.Contains(members, permission) {
			return true
		}
	}
	return false
}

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
