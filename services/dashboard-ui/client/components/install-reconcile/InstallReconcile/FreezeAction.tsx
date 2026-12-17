import { useId, useState } from 'react'
import { useForm, useStore } from '@tanstack/react-form'
import { DateTime } from 'luxon'
import { z } from 'zod'
import { Banner } from '@/components/common/Banner'
import { Button } from '@/components/common/Button'
import { Text } from '@/components/common/Text'
import { FormInput } from '@/components/common/form/FormInput'
import { FormRadioGroup } from '@/components/common/form/FormRadioGroup'
import { FormErrorBanner } from '@/components/common/form/FormErrorBanner'
import { Modal, type IModal } from '@/components/surfaces/Modal'
import { useSurfaces } from '@/hooks/use-surfaces'
import type {
  TAPIError,
  TInstallReconcile,
  TInstallReconcileResource,
  TSetFreezeBody,
} from '@/types'

interface IFreezeAction {
  data: TInstallReconcile
  resource: TInstallReconcileResource
  onFreeze: (body: TSetFreezeBody) => Promise<void>
}

const schema = z
  .object({
    scope: z.enum(['resource', 'dependents', 'both']),
    reason: z.string().max(500),
    reminder: z.union([z.literal(''), z.iso.date()]),
    end: z.enum(['manual', 'duration', 'time']),
    minutes: z.string(),
    deadline: z.string(),
  })
  .superRefine(({ end, minutes, deadline }, ctx) => {
    if (
      end === 'duration' &&
      !z.coerce.number().int().min(1).max(525600).safeParse(minutes).success
    ) {
      ctx.addIssue({
        code: 'custom',
        path: ['minutes'],
        message: 'Enter 1 to 525600 whole minutes.',
      })
    }
    if (
      end === 'time' &&
      !(DateTime.fromISO(deadline, { zone: 'utc' }).toMillis() > Date.now())
    ) {
      ctx.addIssue({
        code: 'custom',
        path: ['deadline'],
        message: 'Choose a future date and time in UTC.',
      })
    }
  })

export const FreezeAction = (props: IFreezeAction) => {
  const { addModal } = useSurfaces()
  const { resource, data } = props
  const hold = data.freezes?.find((h) => h.resource_id === resource.id)
  const label = hold
    ? 'Manage freeze'
    : resource.kind === 'stack'
      ? 'Freeze dependents'
      : 'Freeze'
  return (
    <Button
      size="sm"
      aria-label={`${label} for ${resource.name}`}
      onClick={() => addModal(<FreezeModal {...props} />, 'reconcile-freeze')}
    >
      {label}
    </Button>
  )
}

export const FreezeModal = ({
  data,
  resource,
  onFreeze,
  ...modal
}: IFreezeAction & Omit<IModal, 'resource'>) => {
  const { removeModal } = useSurfaces()
  const fieldId = useId()
  const [error, setError] = useState<TAPIError>()
  const hold = data.freezes?.find((h) => h.resource_id === resource.id)
  const [release, setRelease] = useState(false)
  const expected = hold
    ? { freeze_id: hold.id, expected_edits: (hold.revisions?.length || 1) - 1 }
    : {}
  const stack = resource.kind === 'stack'
  const deadline = hold?.expires_at
    ? DateTime.fromISO(hold.expires_at).toUTC().toFormat("yyyy-MM-dd'T'HH:mm")
    : ''
  const form = useForm({
    defaultValues: {
      scope: hold?.scope ?? (stack ? 'dependents' : 'resource'),
      reason: hold?.reason ?? '',
      reminder: hold?.reminder ?? '',
      end: deadline ? 'time' : 'manual',
      minutes: '60',
      deadline,
    } as z.infer<typeof schema>,
    validators: { onChange: schema, onSubmit: release ? undefined : schema },
    onSubmit: async ({ value }) => {
      setError(undefined)
      try {
        await onFreeze(
          release
            ? {
                scope: 'release',
                resource_id: resource.id!,
                ...expected,
              }
            : {
                ...expected,
                resource_id: resource.id!,
                scope: value.scope,
                reason: value.reason,
                reminder: value.reminder,
                ...(value.end === 'duration' && {
                  duration_minutes: Number(value.minutes),
                }),
                ...(value.end === 'time' && {
                  expires_at:
                    value.deadline === deadline
                      ? hold?.expires_at
                      : DateTime.fromISO(value.deadline, {
                          zone: 'utc',
                        }).toISO()!,
                }),
              }
        )
        if (modal.modalId) removeModal(modal.modalId, modal.modalKey)
      } catch (err) {
        setError(err as TAPIError)
      }
    },
  })
  const values = useStore(form.store, (s) => s.values)
  const scope = release ? hold?.scope : values.scope
  const pending = useStore(form.store, (s) => s.isSubmitting)
  const canSubmit = useStore(form.store, (s) => s.canSubmit)
  const affected = (data.resources ?? []).filter(
    (r) =>
      stack ||
      (r.id === resource.id
        ? scope !== 'dependents'
        : scope !== 'resource' && resource.dependent_ids?.includes(r.id!))
  )
  const retained = (r: TInstallReconcileResource) =>
    r.frozen_by?.some((id) => id !== resource.id)
  const previous = (data.resources ?? []).filter((r) =>
    r.frozen_by?.includes(resource.id!)
  )
  const removed = previous.filter((r) => release || !affected.includes(r))
  const remaining = (release ? previous : [...affected, ...removed]).filter(
    retained
  )
  const released = removed.filter((r) => !retained(r))
  const changed = release ? released : affected.filter((r) => !retained(r))
  const action = release ? 'Unfreeze' : hold ? 'Manage freeze for' : 'Freeze'
  const subject = stack ? 'stack dependents' : resource.name
  const unchanged =
    hold &&
    scope === hold.scope &&
    values.reason.trim() === (hold.reason ?? '') &&
    (deadline
      ? values.end === 'time' && values.deadline === deadline
      : values.end === 'manual') &&
    values.reminder === (hold.reminder ?? '')
  return (
    <Modal
      {...modal}
      heading={`${action} ${subject}${hold && !release ? '' : '?'}`}
      footerActions={
        hold && (
          <Button
            disabled={pending}
            onClick={() => {
              setError(undefined)
              setRelease(!release)
            }}
          >
            {release ? 'Back to edit' : 'Unfreeze'}
          </Button>
        )
      }
      primaryActionTrigger={{
        children: pending
          ? 'Saving…'
          : release
            ? 'Remove freeze'
            : hold
              ? 'Save changes'
              : 'Save freeze',
        variant: 'primary',
        disabled: pending || (!release && (!canSubmit || unchanged)),
        onClick: () => {
          if (release) form.reset()
          void form.handleSubmit()
        },
      }}
    >
      <div className="flex flex-col gap-4">
        <FormErrorBanner error={error} fallback="Unable to update freeze" />
        {data.latest_run?.active && (
          <Banner theme="warn">
            This change takes effect next cycle. The active cycle can still
            deploy resources in its original scope.
          </Banner>
        )}
        {stack && (
          <Text>
            Stack dependents include the sandbox and every component. The
            customer can still apply the stack.
          </Text>
        )}
        {release && hold ? (
          <Text>
            Frozen by {hold.created_by_id}. {hold.reason || 'No reason given.'}
            {hold.reminder && ` Reminder: ${hold.reminder}.`}
          </Text>
        ) : !stack &&
          (!!resource.dependent_ids?.length ||
            (hold && hold.scope !== 'resource')) ? (
          <form.Field name="scope">
            {(field) => (
              <FormRadioGroup
                field={field}
                label="What should reconciliation skip?"
                options={[
                  {
                    value: 'resource',
                    label: 'This resource only',
                    description:
                      'Dependents can still use its current outputs.',
                  },
                  {
                    value: 'dependents',
                    label: 'Dependents only',
                    description: 'This resource can still reconcile.',
                  },
                  { value: 'both', label: 'This resource and all dependents' },
                ]}
              />
            )}
          </form.Field>
        ) : null}
        <div className="flex flex-col gap-1">
          <Text weight="strong">
            {release
              ? 'Released'
              : hold
                ? 'Frozen after saving'
                : 'Newly frozen'}{' '}
            ({changed.length})
          </Text>
          <Text family="mono" className="break-words">
            {changed.map((r) => r.name).join(', ') || 'None'}
          </Text>
          {!release && !!released.length && (
            <Text>
              Released after saving: {released.map((r) => r.name).join(', ')}.
            </Text>
          )}
          {!!remaining.length && (
            <Text variant="subtext">
              Also frozen by other holds:{' '}
              {remaining.map((r) => r.name).join(', ')}.
            </Text>
          )}
        </div>
        {(release || !!released.length) && (
          <Text>
            {data.mode === 'off'
              ? 'Freezes do not affect deployments while reconciliation is off.'
              : data.mode === 'continuous'
                ? 'Continuous reconciliation checks the latest changes as soon as the install is idle.'
                : 'Released resources are eligible the next time you reconcile.'}
          </Text>
        )}
        {!release && (
          <>
            {scope !== 'resource' && (
              <Text variant="subtext">
                New dependents also inherit this freeze.
              </Text>
            )}
            <div className="grid gap-3 sm:grid-cols-2">
              <form.Field name="reason">
                {(field) => (
                  <FormInput
                    field={field}
                    id={`${fieldId}-reason`}
                    labelProps={{ labelText: 'Reason (optional)' }}
                    maxLength={500}
                  />
                )}
              </form.Field>
              <form.Field name="reminder">
                {(field) => (
                  <FormInput
                    field={field}
                    id={`${fieldId}-reminder`}
                    type="date"
                    labelProps={{ labelText: 'Reminder date (optional)' }}
                    helperText="A reminder does not release the freeze."
                  />
                )}
              </form.Field>
            </div>
            <form.Field name="end">
              {(field) => (
                <FormRadioGroup
                  field={field}
                  label="When should the freeze end?"
                  optionsClassName="sm:flex-row sm:flex-wrap sm:gap-4"
                  options={[
                    { value: 'manual', label: 'Manually' },
                    { value: 'duration', label: 'After a duration' },
                    { value: 'time', label: 'At a specific time' },
                  ]}
                />
              )}
            </form.Field>
            {values.end !== 'manual' && data.mode === 'continuous' && (
              <Banner theme="warn">
                Continuous reconciliation may deploy pending changes
                automatically when this freeze expires.
              </Banner>
            )}
            {values.end === 'duration' && (
              <form.Field name="minutes">
                {(field) => (
                  <FormInput
                    field={field}
                    id={`${fieldId}-minutes`}
                    type="number"
                    min={1}
                    max={525600}
                    labelProps={{ labelText: 'Duration in minutes' }}
                    helperText="Starts when you save the freeze."
                  />
                )}
              </form.Field>
            )}
            {values.end === 'time' && (
              <form.Field name="deadline">
                {(field) => (
                  <FormInput
                    field={field}
                    id={`${fieldId}-deadline`}
                    type="datetime-local"
                    labelProps={{ labelText: 'Expiration date and time (UTC)' }}
                  />
                )}
              </form.Field>
            )}
          </>
        )}
      </div>
    </Modal>
  )
}
