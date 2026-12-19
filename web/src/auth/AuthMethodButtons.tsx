import { useI18n } from '../i18n'

interface AuthMethodButtonsProps {
  methods: string[]
  disabled?: boolean
  onProvider: (method: 'google' | 'apple') => void
}

export function AuthMethodButtons({ methods, disabled, onProvider }: AuthMethodButtonsProps) {
  const { t } = useI18n()
  const providers: Array<{ key: 'google' | 'apple'; label: string }> = []
  if (methods.includes('google')) providers.push({ key: 'google', label: t('continue_google') })
  if (methods.includes('apple')) providers.push({ key: 'apple', label: t('continue_apple') })
  if (providers.length === 0) return null
  return (
    <div className="provider-actions">
      <p className="muted">{t('or_continue')}</p>
      {providers.map((provider) => (
        <button
          key={provider.key}
          type="button"
          className="ds-button ds-button--secondary ds-button--block"
          disabled={disabled}
          onClick={() => onProvider(provider.key)}
        >
          {provider.label}
        </button>
      ))}
    </div>
  )
}
