import type { TInstallStackVersion } from '@/types'
import {
  NO_OP_NOTE,
  summarizeDiffSections,
  type IPlanDiffGroup,
  type IPlanDiffSection,
  type TDiffOperation,
} from '.'

export const STACK_DIFF_OPERATIONS = [
  'create',
  'update',
  'delete',
  'no-op',
] as const

// A version leaves these states once the customer has run it; `outdated`
// means it was applied and later superseded.
const APPLIED_STATUSES = new Set(['active', 'outdated'])

const versionStatus = (version?: TInstallStackVersion) =>
  version?.composite_status?.status as string | undefined

const wasApplied = (version: TInstallStackVersion) =>
  APPLIED_STATUSES.has(versionStatus(version) ?? '') ||
  Boolean(version.runs?.length)

export interface IStackVersionPair {
  applied?: TInstallStackVersion
  pending?: TInstallStackVersion
}

// `versions` is newest first, as ctl-api returns them. Without `pendingId`
// the newest version is pending unless it is already applied.
export const stackVersionsToDiff = (
  versions: TInstallStackVersion[] = [],
  pendingId?: string
): IStackVersionPair => {
  const pendingIndex = pendingId
    ? versions.findIndex(({ id }) => id === pendingId)
    : versions[0] && !wasApplied(versions[0])
      ? 0
      : -1
  const pending = pendingIndex >= 0 ? versions[pendingIndex] : undefined
  const applied = versions
    .slice(pendingIndex >= 0 ? pendingIndex + 1 : 0)
    .find(wasApplied)

  return { applied, pending }
}

const decode = (value?: string): string => {
  if (!value) return ''
  try {
    JSON.parse(value)
    return value
  } catch {
    try {
      return atob(value)
    } catch {
      return value
    }
  }
}

interface ITemplate {
  text: string
  language: string
  extension: string
}

const parseTemplate = (value?: string): ITemplate => {
  const raw = decode(value)
  try {
    return {
      text: JSON.stringify(JSON.parse(raw), null, 2),
      language: 'json',
      extension: 'json',
    }
  } catch {
    return { text: raw, language: 'yaml', extension: 'yaml' }
  }
}

interface ITfvars {
  inputs: string
  provider: string
  secrets: string
}

const parseTfvars = (value?: string): ITfvars => {
  const empty = { inputs: '', provider: '', secrets: '' }
  const raw = decode(value)
  if (!raw) return empty
  try {
    const rec = JSON.parse(raw) as Record<string, unknown>
    const secrets = String(rec.secrets_tfvars ?? '')
    const legacy = String(rec.tfvars ?? '')
    return {
      inputs: String(rec.inputs_tfvars ?? '') || (secrets ? '' : legacy),
      provider: String(rec.provider_tfvars ?? ''),
      secrets,
    }
  } catch {
    return empty
  }
}

const formatMap = (value: unknown): string =>
  value && typeof value === 'object' && Object.keys(value).length
    ? JSON.stringify(value, null, 2)
    : ''

const operationFor = (before: string, after: string): TDiffOperation => {
  if (before === after) return 'no-op'
  if (!before) return 'create'
  if (!after) return 'delete'
  return 'update'
}

interface ISectionInput {
  id: string
  title: string
  description: string
  before: string
  after: string
  language: string
  filename: string
}

const section = (input: ISectionInput): IPlanDiffSection[] => {
  if (!input.before && !input.after) return []
  const operation = operationFor(input.before, input.after)

  // An unchanged file renders as an empty diff, so show the note alone.
  const unchanged = operation === 'no-op'

  return [
    {
      ...input,
      before: unchanged ? '' : input.before,
      after: unchanged ? '' : input.after,
      operation,
      searchable: [input.title, input.description, input.filename],
      note: unchanged ? NO_OP_NOTE : undefined,
    },
  ]
}

export const stackVersionDiff = ({
  applied,
  pending,
}: IStackVersionPair): IPlanDiffGroup => {
  const beforeTemplate = parseTemplate(applied?.contents)
  const afterTemplate = parseTemplate(pending?.contents)
  const beforeTfvars = parseTfvars(applied?.terraform_contents)
  const afterTfvars = parseTfvars(pending?.terraform_contents)
  const templateExtension = afterTemplate.text
    ? afterTemplate.extension
    : beforeTemplate.extension

  const sections = [
    ...section({
      id: 'template',
      title: 'Stack template',
      description: 'Template the customer runs in their cloud account',
      before: beforeTemplate.text,
      after: afterTemplate.text,
      language: afterTemplate.text
        ? afterTemplate.language
        : beforeTemplate.language,
      filename: `stack-template.${templateExtension}`,
    }),
    ...section({
      id: 'inputs-tfvars',
      title: 'Input variables',
      description: 'Terraform variables for the install inputs',
      before: beforeTfvars.inputs,
      after: afterTfvars.inputs,
      language: 'terraform',
      filename: 'inputs.tfvars',
    }),
    ...section({
      id: 'provider-tfvars',
      title: 'Provider variables',
      description: 'Terraform variables for the cloud provider',
      before: beforeTfvars.provider,
      after: afterTfvars.provider,
      language: 'terraform',
      filename: 'provider.tfvars',
    }),
    ...section({
      id: 'secrets-tfvars',
      title: 'Secret variables',
      description: 'Terraform variables for the install secrets',
      before: beforeTfvars.secrets,
      after: afterTfvars.secrets,
      language: 'terraform',
      filename: 'secrets.tfvars',
    }),
    ...section({
      id: 'custom-stack-parameters',
      title: 'Custom stack parameters',
      description: 'Parameters passed to the custom stack template',
      before: formatMap(applied?.custom_stacks_input_parameters_map),
      after: formatMap(pending?.custom_stacks_input_parameters_map),
      language: 'json',
      filename: 'custom-stack-parameters.json',
    }),
    ...section({
      id: 'custom-stack-outputs',
      title: 'Custom stack outputs',
      description: 'Outputs read from the custom stack',
      before: formatMap(applied?.custom_stacks_output_map),
      after: formatMap(pending?.custom_stacks_output_map),
      language: 'json',
      filename: 'custom-stack-outputs.json',
    }),
  ]

  return {
    id: 'stack',
    title: 'Stack changes',
    description: applied
      ? undefined
      : 'No stack version has been applied yet. Everything below is new.',
    searchPlaceholder: 'Search by section or file',
    sections,
    summary: summarizeDiffSections(sections),
  }
}
