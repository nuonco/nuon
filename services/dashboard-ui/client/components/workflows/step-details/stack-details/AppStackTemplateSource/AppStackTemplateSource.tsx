import { Banner } from '@/components/common/Banner'
import { Card } from '@/components/common/Card'
import { ClickToCopyButton } from '@/components/common/ClickToCopy'
import { Code } from '@/components/common/Code'
import {
  KeyValueList,
  KeyValueListSkeleton,
} from '@/components/common/KeyValueList'
import { Link } from '@/components/common/Link'
import { Text } from '@/components/common/Text'
import { objectToKeyValueArray } from '@/utils/data-utils'

// Where an install's await-stack step got its template from: the app
// version's shared template (built once per app config, during the App
// Branch run), or a per-install render because the install has a structural
// override. This sits above AwaitAWSDetails, which renders the template itself
// either way. Shared templates are AWS only.

interface IAppStackTemplateSource {
  templateUrl?: string
  parameterValues?: Record<string, string>
  loading?: boolean
}

export const AppStackTemplateSource = ({
  templateUrl,
  parameterValues,
  loading,
}: IAppStackTemplateSource) => {
  const values = objectToKeyValueArray(parameterValues)

  return (
    <div className="flex flex-col gap-4">
      <Card>
        <Text weight="strong">
          CloudFormation template from this app version
        </Text>
        <Text variant="subtext" theme="neutral">
          This install shares its stack template with every other install on the
          same app version. The template was built once during the App Branch
          run and is parametrized per install below.
        </Text>
        {templateUrl && (
          <span className="flex justify-between items-center gap-4">
            <Link href={templateUrl} target="_blank" rel="noopener noreferrer">
              <Code className="break-all">{templateUrl}</Code>
            </Link>
            <ClickToCopyButton className="shrink-0" textToCopy={templateUrl} />
          </span>
        )}
      </Card>

      <Card>
        <Text weight="strong">Install parameter values</Text>
        <Text variant="subtext" theme="neutral">
          Values this install substitutes into the shared template.
        </Text>
        {loading ? <KeyValueListSkeleton /> : <KeyValueList values={values} />}
      </Card>
    </div>
  )
}

interface IPerInstallStackTemplateFallback {
  fallbackReason: string
}

// Shown instead of AppStackTemplateSource when the install has a structural
// override and fell back to today's per-install render.
export const PerInstallStackTemplateFallback = ({
  fallbackReason,
}: IPerInstallStackTemplateFallback) => (
  <Banner theme="neutral">
    <Text weight="strong">Using a per-install template</Text>
    <Text variant="subtext">{fallbackReason}</Text>
  </Banner>
)
