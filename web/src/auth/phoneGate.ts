import type { PublicClientConfig, User } from '../types'

// The isolated test-only phone fallback is honored only while the server exposes it in
// the client config (never in production). With the flag off the marker is inert.
export function testPhoneFallbackEnabled(config: PublicClientConfig | null | undefined): boolean {
  return Boolean(config?.auth.test_phone_fallback)
}

export function phoneRequirementMet(
  user: User | null | undefined,
  config: PublicClientConfig | null | undefined,
): boolean {
  if (!user) return false
  if (user.phone_verified) return true
  return Boolean(
    testPhoneFallbackEnabled(config) && user.phone_test_verified && user.phone_number,
  )
}

export function phoneIsTestVerified(
  user: User | null | undefined,
  config: PublicClientConfig | null | undefined,
): boolean {
  return Boolean(
    user && !user.phone_verified && phoneRequirementMet(user, config) && user.phone_test_verified,
  )
}
