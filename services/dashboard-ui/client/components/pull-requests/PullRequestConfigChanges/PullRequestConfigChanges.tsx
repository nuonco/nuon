import type { ComponentProps } from 'react'
import { TemplateChangesContent } from '@/components/branches/ConfigChanges'

export type IPullRequestConfigChanges = ComponentProps<
  typeof TemplateChangesContent
>

export const PullRequestConfigChanges = (props: IPullRequestConfigChanges) => (
  <TemplateChangesContent {...props} />
)
