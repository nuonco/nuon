import { useEffect, useMemo, useState } from 'react'
import { Banner } from '@/components/common/Banner'
import { Text } from '@/components/common/Text'
import { Input } from '@/components/common/form/Input'
import { Label } from '@/components/common/form/Label'
import { RadioInput } from '@/components/common/form/RadioInput'
import { Select } from '@/components/common/form/Select'
import { cn } from '@/utils/classnames'
import { EntityMultiSelect } from '../EntityMultiSelect'
import { labelsToQueryString, parseLabelsQuery } from '../parse'
import {
  ALL_TARGET_KINDS,
  TARGET_KIND_LABELS,
  TARGET_KIND_LABELS_PLURAL,
  TARGET_KIND_LABELS_SINGULAR,
  firstPopulatedKind,
  type Predicate,
  type SubscriptionMatch,
  type TargetKind,
} from '../types'

type MatchMode = 'all' | 'specific'

export const MatchPicker = ({
  value,
  onChange,
  disabled,
  appOptions = [],
  appsLoading = false,
}: {
  value: SubscriptionMatch | undefined
  onChange: (next: SubscriptionMatch | undefined) => void
  disabled?: boolean
  appOptions?: Array<{ value: string; label: string }>
  appsLoading?: boolean
}) => {
  const initialKind = firstPopulatedKind(value) ?? 'installs'
  const initialMode: MatchMode = value ? 'specific' : 'all'
  const initialPredicate: Predicate = derivePredicate(value, initialKind)
  const initialLabels = useMemo(() => {
    const tm = value?.[initialKind]
    return labelsToQueryString(tm?.selector?.match_labels)
  }, [value, initialKind])
  const initialExcludeLabels = useMemo(() => {
    const tm = value?.[initialKind]
    return labelsToQueryString(tm?.selector?.not_match_labels)
  }, [value, initialKind])

  const [mode, setMode] = useState<MatchMode>(initialMode)
  const [kind, setKind] = useState<TargetKind>(initialKind)
  const [predicate, setPredicate] = useState<Predicate>(initialPredicate)
  const [labelsRaw, setLabelsRaw] = useState<string>(initialLabels)
  const [excludeLabelsRaw, setExcludeLabelsRaw] =
    useState<string>(initialExcludeLabels)
  const [appId, setAppId] = useState<string | undefined>(undefined)

  const needsApp =
    kind === 'components' || kind === 'actions' || kind === 'app_branches'

  useEffect(() => {
    if (mode === 'all') {
      onChange(undefined)
      return
    }
    if (predicate === 'any') {
      onChange({ [kind]: {} })
      return
    }
    if (predicate === 'specific') {
      const ids = value?.[kind]?.ids ?? []
      onChange({ [kind]: { ids } })
      return
    }
    const include = parseLabelsQuery(labelsRaw)
    const exclude = parseLabelsQuery(excludeLabelsRaw)
    const selector: {
      match_labels?: typeof include
      not_match_labels?: typeof exclude
    } = {}
    if (Object.keys(include).length > 0) selector.match_labels = include
    if (Object.keys(exclude).length > 0) selector.not_match_labels = exclude
    onChange({ [kind]: { selector } })
  }, [mode, kind, predicate, labelsRaw, excludeLabelsRaw])

  const handleKindChange = (next: TargetKind) => {
    if (next === kind) return
    setKind(next)
    setAppId(undefined)
    setLabelsRaw('')
    setExcludeLabelsRaw('')
  }

  const handleAppChange = (nextAppId: string) => {
    if (nextAppId === appId) return
    setAppId(nextAppId)
    onChange({ [kind]: { ids: [] } })
  }

  return (
    <fieldset
      disabled={disabled}
      className={cn('flex flex-col gap-4', { 'opacity-60': disabled })}
    >
      <div className="flex flex-col gap-2">
        <Label>What should this match?</Label>
        <div className="flex flex-col gap-1">
          <RadioInput
            name="match-picker-mode"
            value="all"
            checked={mode === 'all'}
            onChange={() => setMode('all')}
            labelProps={{ labelText: 'Everything in this org' }}
            disabled={disabled}
          />
          <RadioInput
            name="match-picker-mode"
            value="specific"
            checked={mode === 'specific'}
            onChange={() => setMode('specific')}
            labelProps={{ labelText: 'Specific resources' }}
            disabled={disabled}
          />
        </div>
      </div>

      {mode === 'specific' ? (
        <>
          <div className="flex flex-col gap-2">
            <Label>Resource type</Label>
            <div className="flex flex-wrap gap-1">
              {ALL_TARGET_KINDS.map((k) => (
                <RadioInput
                  key={k}
                  name="match-picker-kind"
                  value={k}
                  checked={kind === k}
                  onChange={() => handleKindChange(k)}
                  labelProps={{ labelText: TARGET_KIND_LABELS[k] }}
                  disabled={disabled}
                />
              ))}
            </div>
          </div>

          <div className="flex flex-col gap-2">
            <Label>Match by</Label>
            <div className="flex flex-col gap-1">
              <RadioInput
                name="match-picker-predicate"
                value="any"
                checked={predicate === 'any'}
                onChange={() => setPredicate('any')}
                labelProps={{
                  labelText: `Any ${TARGET_KIND_LABELS_SINGULAR[kind]}`,
                }}
                disabled={disabled}
              />
              <RadioInput
                name="match-picker-predicate"
                value="specific"
                checked={predicate === 'specific'}
                onChange={() => setPredicate('specific')}
                labelProps={{
                  labelText: `Specific ${TARGET_KIND_LABELS_PLURAL[kind]}`,
                }}
                disabled={disabled}
              />
              <RadioInput
                name="match-picker-predicate"
                value="labels"
                checked={predicate === 'labels'}
                onChange={() => setPredicate('labels')}
                labelProps={{ labelText: 'By labels' }}
                disabled={disabled}
              />
            </div>
          </div>

          {predicate === 'specific' && needsApp ? (
            <div className="flex flex-col gap-2">
              <Select
                labelProps={{ labelText: 'App' }}
                placeholder={
                  appsLoading ? 'Loading apps…' : 'Select an app…'
                }
                options={appOptions}
                value={appId ?? ''}
                onChange={(value) => handleAppChange(value)}
                searchable
                disabled={disabled || appsLoading}
              />
              <Text variant="subtext" theme="neutral">
                {TARGET_KIND_LABELS[kind]} are scoped to a single app. To match
                across apps, use <em>By labels</em> instead.
              </Text>
            </div>
          ) : null}

          {predicate === 'specific' && (!needsApp || appId) ? (
            <div className="flex flex-col gap-2">
              <Label>{TARGET_KIND_LABELS[kind]}</Label>
              <EntityMultiSelect
                kind={kind}
                appId={appId}
                selectedIds={value?.[kind]?.ids ?? []}
                onChange={(ids) => onChange({ [kind]: { ids } })}
                disabled={disabled}
              />
            </div>
          ) : null}

          {predicate === 'labels' ? (
            <div className="flex flex-col gap-4">
              <div className="flex flex-col gap-2">
                <Input
                  labelProps={{ labelText: 'Include labels' }}
                  placeholder="env=prod, tier=critical, owner=*"
                  value={labelsRaw}
                  onChange={(e) => setLabelsRaw(e.target.value)}
                  disabled={disabled}
                />
                <Text variant="subtext" theme="neutral">
                  Match {TARGET_KIND_LABELS_PLURAL[kind]} where every listed key
                  matches. Use <code>key=*</code> (or just <code>key</code>) to
                  match any value for a key. Leave blank to match everything
                  except the exclusions below.
                </Text>
              </div>
              <div className="flex flex-col gap-2">
                <Input
                  labelProps={{ labelText: 'Exclude labels' }}
                  placeholder="env=stage"
                  value={excludeLabelsRaw}
                  onChange={(e) => setExcludeLabelsRaw(e.target.value)}
                  disabled={disabled}
                />
                <Text variant="subtext" theme="neutral">
                  Drop {TARGET_KIND_LABELS_PLURAL[kind]} where any listed key
                  matches — e.g. <code>env=stage</code> to skip stage installs
                  without enumerating every prod env value.
                </Text>
              </div>
              {labelsRaw.trim().length === 0 &&
              excludeLabelsRaw.trim().length === 0 ? (
                <Banner theme="warn">
                  Add at least one include or exclude key (e.g.{' '}
                  <code>env=prod</code> or <code>env=stage</code>) — an empty
                  selector matches nothing.
                </Banner>
              ) : null}
            </div>
          ) : null}
        </>
      ) : null}
    </fieldset>
  )
}

const derivePredicate = (
  m: SubscriptionMatch | undefined,
  kind: TargetKind
): Predicate => {
  const tm = m?.[kind]
  if (!tm) return 'any'
  if (tm.selector?.match_labels || tm.selector?.not_match_labels) return 'labels'
  if (tm.ids && tm.ids.length > 0) return 'specific'
  return 'any'
}
