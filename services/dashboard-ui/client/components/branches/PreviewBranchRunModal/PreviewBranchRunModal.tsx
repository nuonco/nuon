import { Banner } from '@/components/common/Banner'
import { Select } from '@/components/common/form/Select'
import { Text } from '@/components/common/Text'
import { ToggleButton } from '@/components/common/ToggleButton'
import { Modal, type IModal } from '@/components/surfaces/Modal'
import type {
  TAppBranchRunPreviewMode,
  TPreviewSourcePR,
} from '@/types'
import { previewModeDisplayLabel } from '@/components/branches/shared/preview-mode'

export interface IPreviewBranchRunModal extends Omit<IModal, 'onSubmit'> {
  branchName: string
  branchDefaultsSummary: string
  hasOverride: boolean
  sourceTab: 'pr' | 'branch'
  onSourceTabChange: (tab: 'pr' | 'branch') => void
  prOptions: TPreviewSourcePR[]
  branchOptions: { name: string; sha?: string }[]
  selectedPR?: TPreviewSourcePR
  onSelectPR: (pr: TPreviewSourcePR) => void
  selectedBranch?: { name: string; sha?: string }
  onSelectBranch: (branch: { name: string; sha?: string }) => void
  installOptions: { value: string; label: string; description?: string }[]
  selectedInstallId: string
  onSelectInstallId: (id: string) => void
  noInstallOptions: boolean
  mode: TAppBranchRunPreviewMode
  onModeChange: (mode: TAppBranchRunPreviewMode) => void
  loadingSources: boolean
  loadingInstalls: boolean
  isPending: boolean
  onConfirm: () => void
}

export const PreviewBranchRunModal = ({
  branchName,
  branchDefaultsSummary,
  hasOverride,
  sourceTab,
  onSourceTabChange,
  prOptions,
  branchOptions,
  selectedPR,
  onSelectPR,
  selectedBranch,
  onSelectBranch,
  installOptions,
  selectedInstallId,
  onSelectInstallId,
  noInstallOptions,
  mode,
  onModeChange,
  loadingSources,
  loadingInstalls,
  isPending,
  onConfirm,
  ...props
}: IPreviewBranchRunModal) => {
  const canSubmit =
    !isPending &&
    !loadingSources &&
    (sourceTab === 'pr' ? !!selectedPR : !!selectedBranch) &&
    (mode === 'build-only' || !!selectedInstallId)

  return (
    <Modal
      heading="Preview run"
      footerActions={
        <div className="flex flex-1 items-center gap-3 min-w-0 mr-auto">
          <Text variant="subtext" weight="strong" className="shrink-0">
            Mode
          </Text>
          <ToggleButton<TAppBranchRunPreviewMode>
            value={mode}
            onChange={onModeChange}
            options={[
              {
                value: 'build-only',
                label: previewModeDisplayLabel('build-only'),
              },
              {
                value: 'plan-only',
                label: previewModeDisplayLabel('plan-only'),
              },
              { value: 'apply', label: previewModeDisplayLabel('apply') },
            ]}
          />
        </div>
      }
      primaryActionTrigger={{
        children: isPending ? 'Triggering...' : 'Trigger preview',
        disabled: !canSubmit,
        onClick: onConfirm,
        variant: 'primary',
      }}
      {...props}
    >
      <div className="flex flex-col gap-5">
        <Text variant="subtext" theme="neutral">
          Branch <strong>{branchName}</strong>
        </Text>

        <Banner theme="info">
          <div className="flex flex-col gap-1">
            <Text variant="subtext" weight="strong">
              Branch defaults
            </Text>
            <Text variant="subtext">{branchDefaultsSummary}</Text>
            {hasOverride ? (
              <Text variant="subtext" theme="neutral">
                Overriding branch defaults for this run.
              </Text>
            ) : (
              <Text variant="subtext" theme="neutral">
                Using branch defaults.
              </Text>
            )}
          </div>
        </Banner>

        <div className="flex flex-col gap-2">
          <Text variant="subtext" weight="strong">
            Source
          </Text>
          <ToggleButton<'pr' | 'branch'>
            value={sourceTab}
            onChange={onSourceTabChange}
            options={[
              { value: 'pr', label: 'Pull request' },
              { value: 'branch', label: 'Branch' },
            ]}
          />
          {sourceTab === 'pr' ? (
            <>
              <Select
                options={prOptions.map((pr) => ({
                  value: String(pr.pr_number),
                  label: `#${pr.pr_number} · ${pr.title}`,
                  description: pr.head_ref,
                }))}
                value={selectedPR ? String(selectedPR.pr_number) : ''}
                onChange={(val) => {
                  const pr = prOptions.find((p) => String(p.pr_number) === val)
                  if (pr) onSelectPR(pr)
                }}
                placeholder={
                  loadingSources
                    ? 'Loading pull requests...'
                    : 'Select a pull request'
                }
                disabled={isPending || loadingSources || prOptions.length === 0}
                searchable
              />
              <Text variant="subtext" theme="neutral">
                Open pull requests onto this branch.
              </Text>
            </>
          ) : (
            <>
              <Select
                options={branchOptions.map((b) => ({
                  value: b.name,
                  label: b.name,
                }))}
                value={selectedBranch?.name ?? ''}
                onChange={(name) => {
                  const branch = branchOptions.find((b) => b.name === name)
                  if (branch) onSelectBranch(branch)
                }}
                placeholder={
                  loadingSources ? 'Loading branches...' : 'Select a branch'
                }
                disabled={
                  isPending || loadingSources || branchOptions.length === 0
                }
                searchable
              />
              <Text variant="subtext" theme="neutral">
                Git branches available for preview.
              </Text>
            </>
          )}
        </div>

        {mode !== 'build-only' && (
          <div className="flex flex-col gap-2">
            <Text variant="subtext" weight="strong">
              Install
            </Text>
            <Select
              options={installOptions}
              value={selectedInstallId}
              onChange={onSelectInstallId}
              placeholder={
                loadingInstalls ? 'Loading installs...' : 'Select an install'
              }
              disabled={
                isPending || loadingInstalls || installOptions.length === 0
              }
              searchable={installOptions.length > 5}
              menuPlacement="bottom"
            />
            {noInstallOptions && !loadingInstalls ? (
              <Text variant="subtext" theme="neutral">
                No installs found for this app. Create an install first.
              </Text>
            ) : (
              <Text variant="subtext" theme="neutral">
                Select an install to preview changes on.
              </Text>
            )}
          </div>
        )}
      </div>
    </Modal>
  )
}
