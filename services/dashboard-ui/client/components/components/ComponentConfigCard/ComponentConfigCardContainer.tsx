import {
  ComponentConfigCard,
  type IComponentConfigCard,
} from './ComponentConfigCard'
import { useComponentConfigButtons } from './use-component-config-buttons'

export const ComponentConfigCardContainer = ({
  config,
  ...props
}: Omit<IComponentConfigCard, 'configButtons'>) => {
  const configButtons = useComponentConfigButtons(config)

  return (
    <ComponentConfigCard
      config={config}
      configButtons={configButtons}
      {...props}
    />
  )
}
