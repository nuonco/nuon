import { useEffect, useMemo, useState } from 'react'
import { useNavigate } from 'react-router'
import { useMutation, useQuery } from '@tanstack/react-query'
import { Text } from '@/components/common/Text'
import { type IModal } from '@/components/surfaces/Modal'
import { Toast } from '@/components/surfaces/Toast'
import { useToast } from '@/hooks/use-toast'
import { useSurfaces } from '@/hooks/use-surfaces'
import {
  getPreviewInstallCandidates,
  getPreviewSources,
  triggerBranchRun,
} from '@/lib'
import type {
  TAPIError,
  TAppBranch,
  TAppBranchConfig,
  TAppBranchRunPreviewMode,
  TAppBranchRunPreviewSource,
  TPreviewSourcePR,
} from '@/types'
import { previewDefaultsFromConfig } from '@/components/branches/shared/PreviewDefaultsEditor'
import {
  formatPreviewDefaultsSummary,
  isPreviewOverride,
  sortPreviewInstallCandidates,
} from '@/components/branches/shared/preview-run-utils'
import { PreviewBranchRunModal } from './PreviewBranchRunModal'

interface IPreviewBranchRunModalContainer extends Omit<IModal, 'onSubmit'> {
  branch: TAppBranch
  currentConfig?: TAppBranchConfig
  appId: string
  orgId: string
  onSuccess?: () => void
}

export const PreviewBranchRunModalContainer = ({
  branch,
  currentConfig,
  appId,
  orgId,
  onSuccess,
  ...props
}: IPreviewBranchRunModalContainer) => {
  const navigate = useNavigate()
  const { addToast } = useToast()
  const { removeModal } = useSurfaces()

  const { data: candidates, isLoading: loadingInstalls } = useQuery({
    queryKey: [
      'preview-install-candidates',
      orgId,
      appId,
      branch.id,
      currentConfig?.id,
    ],
    queryFn: () =>
      getPreviewInstallCandidates({
        orgId,
        appId,
        branchId: branch.id!,
        configId: currentConfig?.id,
      }),
    enabled: !!orgId && !!appId && !!branch.id,
  })

  const availableInstalls = useMemo(
    () => sortPreviewInstallCandidates(candidates?.installs ?? [], branch.id!),
    [candidates?.installs, branch.id]
  )

  const branchDefaults = useMemo(
    () =>
      previewDefaultsFromConfig(
        currentConfig?.preview_config,
        availableInstalls
      ),
    [currentConfig?.preview_config, availableInstalls]
  )

  const hasGithubVCS = !!(
    currentConfig?.connected_github_vcs_config ||
    currentConfig?.public_git_vcs_config
  )

  const branchDefaultsSummary = useMemo(
    () =>
      formatPreviewDefaultsSummary(
        currentConfig?.preview_config,
        availableInstalls,
        {
          includeGithub: hasGithubVCS,
        }
      ),
    [currentConfig?.preview_config, availableInstalls, hasGithubVCS]
  )

  const [sourceTab, setSourceTab] = useState<'pr' | 'branch'>('pr')
  const [selectedPR, setSelectedPR] = useState<TPreviewSourcePR>()
  const [selectedBranch, setSelectedBranch] = useState<{
    name: string
    sha?: string
  }>()
  const [selectedInstallId, setSelectedInstallId] = useState('')
  const [mode, setMode] = useState<TAppBranchRunPreviewMode>('plan-only')
  const [defaultsSynced, setDefaultsSynced] = useState(false)

  useEffect(() => {
    if (loadingInstalls || defaultsSynced) return
    setMode(branchDefaults.mode === 'none' ? 'plan-only' : branchDefaults.mode)
    setSelectedInstallId((prev) => prev || branchDefaults.installId)
    setDefaultsSynced(true)
  }, [
    loadingInstalls,
    defaultsSynced,
    branchDefaults.installId,
    branchDefaults.mode,
  ])

  const { data: sources, isLoading: loadingSources } = useQuery({
    queryKey: ['preview-sources', orgId, appId, branch.id],
    queryFn: () => getPreviewSources({ orgId, appId, branchId: branch.id! }),
    enabled: !!orgId && !!appId && !!branch.id,
  })

  useEffect(() => {
    const prs = sources?.pull_requests ?? []
    if (sourceTab === 'pr' && prs.length > 0 && !selectedPR) {
      setSelectedPR(prs[0])
    }
  }, [sources?.pull_requests, sourceTab, selectedPR])

  useEffect(() => {
    const branches = sources?.branches ?? []
    if (sourceTab === 'branch' && branches.length > 0 && !selectedBranch) {
      setSelectedBranch(branches[0])
    }
  }, [sources?.branches, sourceTab, selectedBranch])

  const installOptions = useMemo(
    () =>
      availableInstalls.map((i) => ({
        value: i.id,
        label:
          i.id === branchDefaults.installId ? `${i.name} (default)` : i.name,
        description:
          i.app_branch_id && i.app_branch_id !== branch.id
            ? `On branch ${i.app_branch?.name ?? 'another branch'}`
            : undefined,
      })),
    [availableInstalls, branchDefaults.installId, branch.id]
  )

  const hasOverride = isPreviewOverride(mode, selectedInstallId, branchDefaults)

  const { mutate, isPending } = useMutation({
    mutationFn: () => {
      const source: TAppBranchRunPreviewSource =
        sourceTab === 'pr' ? 'pr' : 'branch'
      const overrideMode = mode !== branchDefaults.mode ? mode : undefined
      const installId =
        mode !== 'build-only' && selectedInstallId
          ? selectedInstallId
          : undefined

      return triggerBranchRun({
        appId,
        branchId: branch.id!,
        orgId,
        request: {
          config_id: currentConfig?.id,
          preview_run: {
            source,
            pr_number: sourceTab === 'pr' ? selectedPR?.pr_number : undefined,
            git_ref:
              sourceTab === 'pr' ? selectedPR?.head_ref : selectedBranch?.name,
            head_sha:
              sourceTab === 'pr' ? selectedPR?.head_sha : selectedBranch?.sha,
            mode: overrideMode,
            install_id: installId,
          },
        },
      })
    },
    onSuccess: (run) => {
      addToast(
        <Toast theme="success" heading="Preview run triggered">
          <Text>Your preview run has been queued.</Text>
        </Toast>
      )
      onSuccess?.()
      removeModal(props.modalId)
      const runId = run.workflow_id ?? run.workflow?.id ?? run.id
      if (runId) {
        navigate(`/${orgId}/apps/${appId}/branches/${branch.id}/runs/${runId}`)
      }
    },
    onError: (error: TAPIError) => {
      addToast(
        <Toast theme="error" heading="Preview run failed">
          <Text>{error.error || 'Unable to trigger preview run.'}</Text>
        </Toast>
      )
    },
  })

  return (
    <PreviewBranchRunModal
      branchName={branch.name || ''}
      branchDefaultsSummary={branchDefaultsSummary}
      hasOverride={hasOverride}
      sourceTab={sourceTab}
      onSourceTabChange={setSourceTab}
      prOptions={sources?.pull_requests ?? []}
      branchOptions={sources?.branches ?? []}
      selectedPR={selectedPR}
      onSelectPR={setSelectedPR}
      selectedBranch={selectedBranch}
      onSelectBranch={setSelectedBranch}
      installOptions={installOptions}
      selectedInstallId={selectedInstallId}
      onSelectInstallId={setSelectedInstallId}
      noInstallOptions={!loadingInstalls && installOptions.length === 0}
      mode={mode}
      onModeChange={setMode}
      loadingSources={loadingSources}
      loadingInstalls={loadingInstalls}
      isPending={isPending}
      onConfirm={() => mutate()}
      {...props}
    />
  )
}
