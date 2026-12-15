import type { TInstallInputs } from '@/types'
import { diffInputValues } from './input-diff'
import {
  ReconcileInputsDetails,
  ReconcileInputsDiff,
} from './ReconcileInputsDetails'

export default { title: 'Features / Installs / Reconcile / Inputs panel' }

const inputs = (values: Record<string, string>): TInstallInputs => ({
  id: 'inp456',
  values,
  redacted_values: Object.fromEntries(
    Object.keys(values).map((key) => [key, '********'])
  ),
})

const current = inputs({
  vpc_cidr: '10.0.0.0/16',
  instance_type: 't3.medium',
  replica_count: '3',
  db_password: '********',
})

export const Values = () => <ReconcileInputsDetails pinned={current} />

export const NoInputs = () => <ReconcileInputsDetails />

const savedAfterStart = inputs({
  vpc_cidr: '10.0.0.0/16',
  instance_type: 't3.large',
  replica_count: '5',
  db_password: '********',
  feature_flag: 'true',
})

export const PinnedDiff = () => (
  <ReconcileInputsDiff rows={diffInputValues(savedAfterStart, current)} />
)

export const HistoricalDiff = () => (
  <ReconcileInputsDiff
    historical
    rows={diffInputValues(current, savedAfterStart)}
  />
)

export const NoDiff = () => (
  <ReconcileInputsDiff rows={diffInputValues(current, current)} />
)
