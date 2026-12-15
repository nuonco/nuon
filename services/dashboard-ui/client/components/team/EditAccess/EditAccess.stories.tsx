export default {
  title: 'Features / Team / Edit access',
}

import { ModalStory } from '@/components/__stories__/helpers'
import {
  accessRoles,
  accountAccess,
  inertBinding,
} from '@/lib/fixtures/account-access'
import { inviteApps, inviteInstalls } from '@/lib/fixtures/invite-roles'
import { fromBinding, type TAccessDraftRow } from '@/utils/access-draft'
import { AccessReview } from './AccessReview'
import { EditAccessModal } from './EditAccess'
import { RoleStep } from './RoleStep'

const noop = () => {}

const base = {
  accountEmail: 'alex@example.com',
  orgId: 'org-acme',
  access: accountAccess,
  roles: accessRoles,
  apps: inviteApps,
  installs: inviteInstalls,
  isPending: false,
  error: null,
  onSave: noop,
}

export const Default = () => (
  <ModalStory>
    <EditAccessModal {...base} />
  </ModalStory>
)

export const MissingScope = () => (
  <ModalStory>
    <EditAccessModal
      {...base}
      access={{
        ...accountAccess,
        bindings: [...(accountAccess.bindings ?? []), inertBinding],
      }}
    />
  </ModalStory>
)

export const ReadOnly = () => (
  <ModalStory>
    <EditAccessModal
      {...base}
      access={{
        ...accountAccess,
        manage: { allowed: false, reason: 'self_edit_forbidden' },
      }}
    />
  </ModalStory>
)

export const Loading = () => (
  <ModalStory>
    <EditAccessModal {...base} access={undefined} accessLoading />
  </ModalStory>
)

export const LoadError = () => (
  <ModalStory>
    <EditAccessModal
      {...base}
      access={undefined}
      accessError={{
        error: 'Internal error',
        description: 'The access snapshot could not be loaded.',
        user_error: false,
      }}
      onRetryAccess={noop}
    />
  </ModalStory>
)

const [orgReader, appEditor, installEditor] = accountAccess.bindings!
const toOrgEditor: TAccessDraftRow = {
  key: orgReader.id!,
  current: orgReader,
  next: {
    roleId: 'role-org-editor',
    scope: { kind: 'org', id: 'org-acme', label: 'acme' },
  },
}

export const RoleWithCautions = () => (
  <ModalStory>
    <RoleStep
      {...base}
      rows={[toOrgEditor]}
      editing={toOrgEditor}
      onCancel={noop}
      onDone={noop}
    />
  </ModalStory>
)

export const LargestCatalog = () => (
  <ModalStory>
    <RoleStep
      {...base}
      rows={[toOrgEditor]}
      editing={{
        ...toOrgEditor,
        next: { ...toOrgEditor.next!, roleId: 'role-org-admin' },
      }}
      onCancel={noop}
      onDone={noop}
    />
  </ModalStory>
)

export const ReviewRoleAndScope = () => (
  <ModalStory>
    <AccessReview
      {...base}
      onUndo={noop}
      onBack={noop}
      rows={[
        {
          key: appEditor.id!,
          current: appEditor,
          next: { ...fromBinding(appEditor), roleId: 'role-app-admin' },
        },
        {
          key: installEditor.id!,
          current: installEditor,
          next: {
            ...fromBinding(installEditor),
            scope: { kind: 'install', id: '*' },
          },
        },
      ]}
    />
  </ModalStory>
)

export const ReviewWithCautions = () => (
  <ModalStory>
    <AccessReview
      accountEmail={base.accountEmail}
      roles={accessRoles}
      rows={[
        toOrgEditor,
        ...[appEditor, installEditor].map((binding) => ({
          key: binding.id!,
          current: binding,
          next: fromBinding(binding),
        })),
      ]}
      error={null}
      isPending={false}
      onUndo={noop}
      onBack={noop}
      onSave={noop}
    />
  </ModalStory>
)
