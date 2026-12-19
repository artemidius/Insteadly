import type { LegalDocumentVersion } from '../types'
import { useI18n } from '../i18n'

export function legalDocumentKey(document: Pick<LegalDocumentVersion, 'document_id' | 'version'>): string {
  return `${document.document_id}@${document.version}`
}

interface LegalCheckboxesProps {
  documents: LegalDocumentVersion[]
  checked: Record<string, boolean>
  onChange: (documentKey: string, checked: boolean) => void
  idPrefix: string
}

export function LegalCheckboxes({ documents, checked, onChange, idPrefix }: LegalCheckboxesProps) {
  const { t, formatDate } = useI18n()
  return (
    <fieldset className="legal-options">
      <legend>{t('signup_legal_required')}</legend>
      {documents.map((document) => {
        const key = legalDocumentKey(document)
        const id = `${idPrefix}-${document.document_id}-${document.version}`
        return (
          <div className="legal-option ds-field" key={key}>
            <input
              className="ds-check"
              id={id}
              type="checkbox"
              checked={checked[key] === true}
              onChange={(event) => onChange(key, event.target.checked)}
            />
            <label className="ds-field__label legal-option__label" htmlFor={id}>
              {t('signup_legal_item', {
                title: document.title,
                version: document.version,
                date: formatDate(document.effective_date),
              })}
            </label>
            <a className="ds-field__help" href={document.path} target="_blank" rel="noreferrer">
              {t('signup_legal_link', { title: document.title })}
            </a>
          </div>
        )
      })}
    </fieldset>
  )
}
