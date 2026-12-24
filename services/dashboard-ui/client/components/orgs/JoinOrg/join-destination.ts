const originOf = (value?: string) => {
  try {
    return value ? new URL(value).origin : undefined
  } catch {
    return undefined
  }
}

export const joinDestination = ({
  orgId,
  returnUrl,
  trustedUrls,
}: {
  orgId: string
  returnUrl: string | null
  trustedUrls: (string | undefined)[]
}) => {
  const origin = originOf(returnUrl ?? undefined)
  const trusted =
    !!origin &&
    /^https?:/.test(origin) &&
    trustedUrls.some((url) => originOf(url) === origin)
  return trusted && returnUrl ? returnUrl : `/${orgId}`
}
