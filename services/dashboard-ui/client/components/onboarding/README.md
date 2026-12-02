# Onboarding

`/onboarding` serves the existing wizard in [`steps/`](./steps): welcome, create an org, download the CLI, create an
app, sync it, and create an install. Set `NUON_ONBOARDING_FIRST_RUN=true` on the dashboard server to serve the
first-run flow instead. That flow lives in [`first-run/`](./first-run) and runs on the same wizard shell: an intro,
then a wizard that creates an app template and a first test install.

## Files

| Path | Purpose |
|------|---------|
| `first-run/IntroScreen.tsx` | Full-screen intro before the stepper. No network calls. |
| `first-run/StartStep.tsx` | Picks the path. Own app: GitHub, name, test cloud, then app + branch + branch config. Example: Kitchen Sink. |
| `first-run/ConnectStep.tsx` | Own path only. Agent prompt from `nuon.co/loop.md`, push detection, fine print, Get help. |
| `first-run/DeployStep.tsx` | Region and auto-approve, waits for an active app config and the branch run's builds, creates the install. |
| `first-run/StackStep.tsx` | Polls the install stack: AWS quick-create link, GCP Terraform, Azure `az` commands. |
| `first-run/WaitProgress.tsx` | Live checklist of the workflow steps behind a wait, plus a rotating Awesome BYOC reference. |
| `first-run/progress.ts` | Maps workflow steps to checklist items. |
| `first-run/ProvisionStep.tsx` | Static preview of what the install builds. Finish opens the deploy workflow. |
| `first-run/KitchenSinkPanel.tsx` | Example path only. What Nuon creates in the test account, shown on Deploy, Stack, and Provision. |
| `first-run/constants.ts` | Clouds, regions, sandbox repos, config stubs, stack copy. |
| `first-run/api.ts` | Multi-call helpers: set up the app and branch, find the active config, create the install. |
| `first-run/resume.ts` | Resolves the org (creating a trial org for a new sign-up) and where to resume. |
| `first-run/steps.tsx` | Step definitions and `buildFirstRunSteps(path, cloud)`. |
| `first-run/*.stories.tsx` | One story file per step, built on the presentational `*View` components. |
| `OnboardingWizard/` | Full-screen layout (nav + step view). `OnboardingWizardLayout` is the presentational shell. |
| `WizardNav/` | Stepper and header (Docs; clicking the logo reveals Skip). Also used by `RunRunbookForm`. |
| `WizardStepView.tsx` | Renders the current step's title, description, and component; owns the transition. |

The route view is `@/views/Onboarding.tsx`. With `NUON_ONBOARDING_FIRST_RUN` set, the dashboard server sends accounts
with no org from `/` to `/onboarding`, and returns GitHub App callbacks there when the `state` is `<orgID>:onboarding`
(`server/internal/handlers/root.go`, `connect.go`). An account that already has an org stays on that org, including
while first-run is unfinished. The browser back button leaves onboarding. The logo leaves it from the intro; inside the wizard it reveals Skip. The Back button on a step still moves to the previous step. Without the flag, `/` still sends accounts with no org to
`/onboarding`, and that page is the existing wizard.

## Paths

| Path | Steps |
|------|-------|
| Own app | Start, Connect, Deploy, Stack, Provision |
| Example app | Start, Deploy, Stack, Provision |

The stepper follows the path: `choosePath(path, cloud)` from `useFirstRun()` swaps the step array. Step IDs are the
journey's step names. Where the wizard reopens comes from the local session, not from which journey steps are complete.

## The `first_run` journey

Progress is stored on the account as the `first_run` user journey (`@/hooks/use-first-run-journey`). The view creates
it on the first visit (a 409 means another tab already did) with the steps `start`, `connect`, `deploy`, `stack`,
`provision`. The example path marks `connect` complete along with `start`.

It is created before the org on purpose: ctl-api's journey create saves the whole account and fails once the account
holds a role. When it cannot be created (an account that already belongs to an org), the flow still runs and nothing
is saved.

Step metadata:

| Key | Written by | Value |
|-----|------------|-------|
| `path` | start | `own` or `example` |
| `cloud` | start | `aws`, `gcp`, or `azure` |
| `app_name` | start | App template name as typed |
| `app_id` | start | App ID |
| `app_branch_id` | start | The `default` branch ID |
| `repo` | start | `owner/repo` the branch tracks |
| `region` | deploy | Region or Azure location |
| `install_id` | deploy | Install ID |
| `workflow_id` | deploy | The install's provision workflow ID |
| `skipped` | any | `"true"` on the step the user skipped from |

Metadata saves resend the step's current `complete` value, because the step PATCH sets `complete` to whatever it is
sent. The step the user is on is stored in this browser (`nuon.first-run-onboarding:<user id>`), with the path, cloud,
and wizard data. Coming back to `/onboarding` opens that step. The journey is only a fallback when this browser has no
saved place. Resume still starts over at Start if a saved app or install returns 404.

- **Skip** saves `skipped` on the current step, completes the journey, and goes to `/<orgID>`. The saved step stays, so opening onboarding again returns there.
- **Finish** completes the journey, clears the saved step, and opens `/<orgID>/installs/<install_id>/history/<workflow_id>`.
- **Re-open onboarding** (user menu) opens `/onboarding` on the saved step. It does not reset the journey.

## What each step calls

| Step | Calls |
|------|-------|
| View | `GET /v1/account`, `POST /v1/account/user-journeys`, `GET /v1/orgs`, `/api/random-name` + `POST /v1/orgs` (409 retried up to 5 times) |
| Start, own | `GET /v1/vcs/connections`, `GET /v1/vcs/connections/:id/repos`, `POST /v1/apps`, `PATCH /v1/apps/:id` (`config_repo`, `config_directory`), `POST /v1/apps/:id/branches`, `POST .../branches/:id/configs` |
| Start, example | `GET /v1/apps?q=`, `POST /v1/apps`, the same branch calls with `public_git_vcs_config` |
| Connect | `GET https://nuon.co/loop.md`, `GET .../branches/:id/runs` every 5 seconds |
| Deploy | `GET /v1/apps/:id/configs` and `GET .../branches/:id/runs` + `GET /v1/workflows/:id/steps` every 2 seconds while waiting, `GET /v1/apps/:id/configs/:config_id?recurse=true`, `POST /v1/apps/:id/installs` |
| Stack | `GET /v1/installs/:id/stack` every 2 seconds, `GET /v1/workflows/:id`, `GET /v1/workflows/:id/steps` every 2 seconds while generating |
| Provision | None until Finish |

Kitchen Sink keeps one config per cloud, so the example path uses `kitchen-sink` (directory `kitchen-sink-aws`,
sandbox `nuonco/aws-eks-sandbox`) for AWS and `kitchen-sink-gcp` (directory `kitchen-sink-gcp`) for GCP.

## Analytics

Every event goes through `trackEvent` and fires with `status: 'ok'` or `'error'` (PostHog is off when the dashboard
has no `posthog_key`, including local runs). `org_id` is a super property once `OrgProvider` mounts.

| Event | Fired from | Props |
|-------|------------|-------|
| `org_create` | View, when onboarding creates the trial org | `orgId`, `source` |
| `vcs_connection_create` | View, on return from the GitHub App | `connectionId`, `source` |
| `app_create` | Start, both paths | `appId`, `path`, `cloud`, `err` (`name_taken` on a 409) |
| `agent_prompt_copy` | Connect, Copy prompt | `appId` |
| `support_chat_open` | Connect, Get help | `source` |
| `install_create` | Deploy | `appId`, `installId`, `path`, `cloud`, `source`, `err` (`missing_input_defaults`) |
| `install_stack_launch` | Stack, launch or get commands | `installId`, `cloud` |
| `onboarding_complete` | Provision, Go to deploy workflow | `installId`, `path`, `cloud` |
| `onboarding_skip` | Skip, revealed by clicking the logo | `step` |
| `onboarding_reopen` | User menu, Re-open onboarding | none |

## Wizard API

```tsx
<OnboardingWizard
  steps={steps}                 // IWizardStepDef[]
  initialStepIndex={0}          // required
  initialSharedData={{}}        // required
  onComplete={() => {}}         // advancing past the last step
  onSkip={(stepId) => {}}       // optional; clicking the logo reveals Skip
/>
```

The provider never reads or writes browser storage. First-run writes the current step from `FirstRunProgress` while the wizard is open. Callers pass where to start.

A step component receives `IWizardStepComponentProps`:

```ts
interface IWizardStepComponentProps {
  isComplete: boolean
  sharedData: Record<string, unknown>
  setSharedData: (key: string, val: unknown) => void
  onAdvance: () => void        // marks the step complete and moves forward
  onGoBack?: () => void        // set on every step after the first
  nextStepTitle?: string
}
```

`useOnboardingWizard()` exposes `steps`, `currentStepIndex`, `completedSteps`, `sharedData`, `markComplete`,
`setSharedData`, `goToStep`, `goNext`, and `goPrev` for steps that need more than `onAdvance`.

## Viewing it

```bash
bun run dev:ladle   # http://localhost:61000 → Features / Onboarding / First run
```

To run the live flow locally, see [services/dashboard-ui/AGENTS.md](../../../AGENTS.md#first-run-onboarding-locally).
