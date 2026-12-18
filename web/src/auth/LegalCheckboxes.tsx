import type { LegalDocumentVersion } from '../types'
import { useI18n } from '../i18n'

interface LegalCheckboxesProps {
  documents: LegalDocumentVersion[]
  checked: Record<string, boolean>
  onChange: (documentID: string, checked: boolean) => void
  idPrefix: string
}

export function LegalCheckboxes({ documents, checked, onChange, idPrefix }: LegalCheckboxesProps) {
  const { t, formatDate } = useI18n()
  return (
    <fieldset className="legal-options">
      <legend>{t('signup_legal_required')}</legend>
      {documents.map((document) => {
        const id = `${idPrefix}-${document.document_id}`
        return (
          <div className="legal-option" key={`${document.document_id}-${document.version}`}>
            <input
              id={id}
              type="checkbox"
              checked={checked[document.document_id] === true}
              onChange={(event) => onChange(document.document_id, event.target.checked)}
            />
            <label htmlFor={id}>
              {t('signup_legal_item', {
                title: document.title,
                version: document.version,
                date: formatDate(document.effective_date),
              })}
            </label>
            <a href={document.path} target="_blank" rel="noreferrer">
              {t('signup_legal_link', { title: document.title })}
            </a>
          </div>
        )
      })}
    </fieldset>
  )
}
