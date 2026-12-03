import { LogoDark } from '@/components/common/Logo/LogoDark'
import { LogoLight } from '@/components/common/Logo/LogoLight'

export const OnboardingLogo = () => (
  <span className="w-fit">
    <span className="sr-only">Nuon</span>
    <LogoLight className="block dark:hidden" />
    <LogoDark className="hidden dark:block" />
  </span>
)
