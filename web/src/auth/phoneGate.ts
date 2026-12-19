import type { User } from '../types'

export function phoneRequirementMet(user: User | null | undefined): boolean {
  return Boolean(user?.phone_verified)
}
