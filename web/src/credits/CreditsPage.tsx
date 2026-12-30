import { type FormEvent, useCallback, useEffect, useMemo, useRef, useState } from 'react'

import { api, ApiError, errorMessage } from '../api'
import { useAuth } from '../auth/AuthProvider'
import { currentFirebaseUser, freshFirebaseIDToken } from '../auth/firebase'
import { phoneRequirementMet } from '../auth/phoneGate'
import { useI18n } from '../i18n'
import { useRouter } from '../router'
import { PageHeader } from '../shell/AppShell'
import type {
  CreditBalance,
  CreditLedgerEntry,
  CreditPack,
  CreditPurchase,
  CreditsPacksResponse,
  CreditWithdrawalRequest,
  PublicMarket,
} from '../types'

function newIdempotencyKey(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID()
  }
  return `checkout-${Date.now()}-${Math.random().toString(36).slice(2)}`
}

function formatMoney(locale: string, minor: number, currency: string): string {
  try {
    return new Intl.NumberFormat(locale, { style: 'currency', currency }).format(minor / 100)
  } catch {
    return `${minor / 100} ${currency}`
  }
}

function formatInZone(locale: string, value: string, timeZone: string): string {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  try {
    return new Intl.DateTimeFormat(locale, {
      dateStyle: 'medium',
      timeStyle: 'short',
      timeZone,
    }).format(date)
  } catch {
    return value
  }
}

export function CreditsPage() {
  const { t, locale, formatDateTime } = useI18n()
  const { navigate, search } = useRouter()
  const { user, config } = useAuth()
  const temporaryCheckout = config?.operations?.temporary_checkout_only === true
  const phoneReady = temporaryCheckout || phoneRequirementMet(user)
  const [markets, setMarkets] = useState<PublicMarket[]>([])
  const [marketId, setMarketId] = useState('')
  const [packInfo, setPackInfo] = useState<CreditsPacksResponse | null>(null)
  const [packsMarketId, setPacksMarketId] = useState('')
  const [packsLoading, setPacksLoading] = useState(false)
  const [packsError, setPacksError] = useState<string | null>(null)
  const [packsUnavailable, setPacksUnavailable] = useState(false)
  const [balance, setBalance] = useState<CreditBalance | null>(null)
  const [ledger, setLedger] = useState<CreditLedgerEntry[]>([])
  const [ledgerCursor, setLedgerCursor] = useState('')
  const [purchases, setPurchases] = useState<CreditPurchase[]>([])
  const [promoCode, setPromoCode] = useState('')
  const [promoSubmitting, setPromoSubmitting] = useState(false)
  const [promoError, setPromoError] = useState<string | null>(null)
  const [promoSuccess, setPromoSuccess] = useState<{ credits: number; expiresAt: string } | null>(null)
  const [withdrawals, setWithdrawals] = useState<CreditWithdrawalRequest[]>([])
  const [withdrawing, setWithdrawing] = useState<string | null>(null)
  const [withdrawalError, setWithdrawalError] = useState<string | null>(null)
  const [loading, setLoading] = useState(true)
  const [loadError, setLoadError] = useState<string | null>(null)
  const [buying, setBuying] = useState<string | null>(null)
  const [checkoutError, setCheckoutError] = useState<string | null>(null)
  const [focusPurchase, setFocusPurchase] = useState<CreditPurchase | null>(null)
  const [purchaseHint] = useState(() => new URLSearchParams(window.location.search).get('purchase'))
  const [checkoutState] = useState(() => new URLSearchParams(window.location.search).get('checkout'))
  const requestedPackId = useMemo(() => new URLSearchParams(search).get('pack') ?? '', [search])
  const requestedMarketId = useMemo(() => new URLSearchParams(search).get('market') ?? '', [search])
  const [selectedPackId, setSelectedPackId] = useState('')
  const [packNotice, setPackNotice] = useState('')
  const preselectHandled = useRef<string | null>(null)
  const focusPreselectedPack = useRef(false)
  const selectedBuyRef = useRef<HTMLButtonElement | null>(null)
  const idempotencyKeys = useRef(new Map<string, string>())

  const loadCredits = useCallback(async () => {
    try {
      const [loadedBalance, loadedLedger, loadedPurchases] = await Promise.all([
        api.creditBalance(),
        api.creditLedger(),
        api.creditPurchases(),
      ])
      setBalance(loadedBalance)
      setLedger(loadedLedger.entries ?? [])
      setLedgerCursor(loadedLedger.next_cursor ?? '')
      setPurchases(loadedPurchases)
      if (loadedBalance.withdrawals_available) {
        setWithdrawals(await api.creditWithdrawals())
      } else {
        setWithdrawals([])
      }
      setLoadError(null)
    } catch (err) {
      setLoadError(errorMessage(err))
    }
  }, [])

  useEffect(() => {
    let cancelled = false
    async function loadInitial() {
      setLoading(true)
      try {
        const loadedMarkets = await api.publicMarkets()
        const available = loadedMarkets.filter((market) => market.available || market.checkout_available)
        if (!cancelled) {
          setMarkets(available)
          const requested = available.find((market) => market.id === requestedMarketId)
          setMarketId(requested?.id ?? available[0]?.id ?? '')
        }
        await loadCredits()
      } catch (err) {
        if (!cancelled) setLoadError(errorMessage(err))
      } finally {
        if (!cancelled) setLoading(false)
      }
    }
    void loadInitial()
    return () => {
      cancelled = true
    }
  }, [loadCredits, requestedMarketId])

  useEffect(() => {
    if (!packInfo || !requestedPackId || packsMarketId !== marketId) return
    const key = `${marketId}:${requestedPackId}`
    if (preselectHandled.current === key) return
    preselectHandled.current = key
    const available = packInfo.packs.some((pack) => pack.offer_id === requestedPackId)
    if (!available) {
      setSelectedPackId('')
      setPackNotice(t('credits_pack_unavailable'))
      return
    }
    setSelectedPackId(requestedPackId)
    setPackNotice('')
    focusPreselectedPack.current = true
  }, [packInfo, requestedPackId, packsMarketId, marketId, t])

  useEffect(() => {
    if (!focusPreselectedPack.current || !selectedPackId || !selectedBuyRef.current) return
    selectedBuyRef.current.focus()
    focusPreselectedPack.current = false
  }, [selectedPackId, packInfo])

  useEffect(() => {
    if (!marketId) return
    let cancelled = false
    setPacksLoading(true)
    setPacksError(null)
    setPacksUnavailable(false)
    api
      .creditsPacks(marketId)
      .then((result) => {
        if (cancelled) return
        setPackInfo(result)
        setPacksMarketId(marketId)
        setPacksUnavailable(!result.checkout_available)
      })
      .catch((err) => {
        if (cancelled) return
        if (err instanceof ApiError && (err.code === 'payments_unavailable' || err.code === 'market_unavailable')) {
          setPackInfo(null)
          setPacksUnavailable(true)
          setPacksError(err.code === 'payments_unavailable' ? t('credits_disabled') : t('credits_market_unavailable'))
        } else {
          setPackInfo(null)
          setPacksError(errorMessage(err))
        }
      })
      .finally(() => {
        if (!cancelled) setPacksLoading(false)
      })
    return () => {
      cancelled = true
    }
  }, [marketId, t])

  useEffect(() => {
    if (!purchaseHint) return
    const hint = purchaseHint
    let cancelled = false
    let timer: number | undefined
    async function poll() {
      try {
        const purchase = await api.creditPurchase(hint)
        if (cancelled) return
        setFocusPurchase(purchase)
        setCheckoutError(null)
        if (purchase.status === 'checkout_pending') {
          timer = window.setTimeout(() => void poll(), 1500)
        } else {
          await loadCredits()
        }
      } catch (err) {
        if (cancelled) return
        if (err instanceof ApiError && err.code === 'not_found') {
          setCheckoutError(t('credits_purchase_not_found'))
        } else {
          setCheckoutError(errorMessage(err))
        }
      }
    }
    void poll()
    return () => {
      cancelled = true
      if (timer !== undefined) window.clearTimeout(timer)
    }
  }, [purchaseHint, loadCredits, t])

  async function handleBuy(pack: CreditPack) {
    if (!marketId) return
    setBuying(pack.offer_id)
    setCheckoutError(null)
    try {
      const slot = `${marketId}:${pack.offer_id}`
      let key = idempotencyKeys.current.get(slot)
      if (!key) {
        key = newIdempotencyKey()
        idempotencyKeys.current.set(slot, key)
      }
      const result = await api.creditsCheckout({
        offer_id: pack.offer_id,
        market_id: marketId,
        idempotency_key: key,
      })
      window.location.assign(result.redirect_url)
    } catch (err) {
      if (err instanceof ApiError && err.code === 'phone_verification_required') {
        setCheckoutError(t('credits_phone_required'))
      } else if (err instanceof ApiError && err.code === 'idempotency_conflict') {
        setCheckoutError(t('credits_idempotency_error'))
      } else if (err instanceof ApiError && err.code === 'payments_unavailable') {
        setCheckoutError(t('credits_disabled'))
      } else {
        setCheckoutError(`${t('credits_checkout_error')} ${errorMessage(err)}`)
      }
    } finally {
      setBuying(null)
    }
  }

  async function handleWithdrawal(purchase: CreditPurchase) {
    setWithdrawing(purchase.id)
    setWithdrawalError(null)
    try {
      const firebaseUser = currentFirebaseUser()
      if (!firebaseUser) {
        setWithdrawalError(t('credits_withdrawal_reauth_error'))
        return
      }
      const token = await freshFirebaseIDToken(firebaseUser)
      const slot = `withdrawal:${purchase.id}`
      let key = idempotencyKeys.current.get(slot)
      if (!key) {
        key = newIdempotencyKey()
        idempotencyKeys.current.set(slot, key)
      }
      await api.requestCreditWithdrawal(purchase.id, token, key)
      // A successful submission consumed this logical request; a later request after a
      // terminal rejection must use a fresh key, not the cached rejected receipt.
      idempotencyKeys.current.delete(slot)
      await loadCredits()
    } catch (err) {
      if (err instanceof ApiError && err.code === 'reauth_required') {
        setWithdrawalError(t('credits_withdrawal_reauth_error'))
      } else {
        setWithdrawalError(`${t('credits_withdrawal_request_error')} ${errorMessage(err)}`)
      }
    } finally {
      setWithdrawing(null)
    }
  }

  async function handlePromoSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (promoSubmitting) return
    const code = promoCode.trim()
    if (!code) {
      setPromoSuccess(null)
      setPromoError(t('credits_promo_required'))
      return
    }
    setPromoSubmitting(true)
    setPromoError(null)
    setPromoSuccess(null)
    try {
      const result = await api.creditsRedeemPromo({ code })
      setPromoSuccess({ credits: result.credits_granted, expiresAt: result.expires_at })
      setPromoCode('')
      await loadCredits()
    } catch (err) {
      if (err instanceof ApiError && err.code === 'promo_code_invalid') {
        setPromoError(t('credits_promo_invalid'))
      } else if (err instanceof ApiError && err.code === 'promo_code_expired') {
        setPromoError(t('credits_promo_expired'))
      } else if (err instanceof ApiError && err.code === 'promo_code_exhausted') {
        setPromoError(t('credits_promo_exhausted'))
      } else if (err instanceof ApiError && err.code === 'promo_code_already_activated') {
        setPromoError(t('credits_promo_already_activated'))
        await loadCredits()
      } else {
        setPromoError(t('credits_promo_error'))
      }
    } finally {
      setPromoSubmitting(false)
    }
  }

  async function handleMoreLedger() {
    if (!ledgerCursor) return
    try {
      const more = await api.creditLedger(ledgerCursor)
      setLedger((previous) => [...previous, ...(more.entries ?? [])])
      setLedgerCursor(more.next_cursor ?? '')
    } catch (err) {
      setLoadError(errorMessage(err))
    }
  }

  const selectedMarket = useMemo(() => markets.find((market) => market.id === marketId) ?? null, [markets, marketId])
  const packs = packInfo?.packs ?? []
  const preCallNotice = packInfo?.pre_call_notice ?? config?.operations?.pre_call_notice ?? ''

  function statusLabel(status: string): string {
    const key = `credits_status_${status}`
    const label = t(key)
    return label === key ? status : label
  }

  function lotStateLabel(state: string): string {
    const key = `credits_lot_state_${state}`
    const label = t(key)
    return label === key ? state : label
  }

  function ledgerKindLabel(kind: string): string {
    const key = `credits_ledger_${kind}`
    const label = t(key)
    return label === key ? kind : label
  }

  function withdrawalStatusLabel(status: string): string {
    const key = `credits_withdrawal_status_${status}`
    const label = t(key)
    return label === key ? status : label
  }

  function withdrawalRefundStatusLabel(status?: string): string {
    if (!status) return t('credits_withdrawal_refund_status_none')
    const key = `credits_withdrawal_refund_status_${status}`
    const label = t(key)
    return label === key ? status : label
  }

  function withdrawalAmountLabel(request: CreditWithdrawalRequest): string {
    if (request.status === 'approved' || request.status === 'refunded') {
      return formatMoney(locale, request.refund_amount_minor, request.currency)
    }
    if (request.status === 'closed_no_refund' || request.status === 'rejected') {
      return t('credits_withdrawal_no_refund')
    }
    return t('credits_withdrawal_amount_pending')
  }

  function sourceLabel(source: string): string {
    const key = `credits_source_${source}`
    const label = t(key)
    return label === key ? source : label
  }

  function taxLabel(tax: string): string {
    const key = `credits_tax_${tax}`
    const label = t(key)
    return label === key ? tax : label
  }

  const focusPaid = focusPurchase?.status === 'paid'
  const focusPending = focusPurchase?.status === 'checkout_pending'
  const focusRefund =
    focusPurchase?.status === 'refunded' ||
    focusPurchase?.status === 'partially_refunded' ||
    focusPurchase?.status === 'chargeback_open' ||
    focusPurchase?.status === 'chargeback_won' ||
    focusPurchase?.status === 'chargeback_lost'
  const focusFailed =
    focusPurchase?.status === 'payment_failed' ||
    focusPurchase?.status === 'needs_review' ||
    focusPurchase?.status === 'expired'

  return (
    <div className="app-page">
      <PageHeader title={t('credits_title')} description={t('credits_body')} />
      <div className="page-body">
        {preCallNotice && (
          <p role="note" className="notice-warning" data-testid="pre-call-notice">
            {preCallNotice}
          </p>
        )}
        {packNotice && (
          <p role="status" className="notice">
            {packNotice}
          </p>
        )}
        {!phoneReady && (
          <p role="note" className="notice">
            {t('credits_phone_required')}{' '}
            <button type="button" className="link" onClick={() => navigate('/app/account')}>
              {t('phone_gate_link')}
            </button>
          </p>
        )}
        {checkoutState === 'cancelled' && (
          <section aria-live="polite">
            <h2>{t('credits_cancel_title')}</h2>
            <p>{t('credits_cancel_body')}</p>
          </section>
        )}
        {checkoutState === 'success' && focusPaid && (
          <section aria-live="polite">
            <h2>{t('credits_success_title')}</h2>
            <p>{t('credits_success_body')}</p>
          </section>
        )}
        {checkoutState === 'success' && focusPending && (
          <section aria-live="polite">
            <h2>{t('credits_processing_title')}</h2>
            <p>{t('credits_processing_body')}</p>
          </section>
        )}
        {focusPurchase && focusRefund && (
          <section aria-live="polite">
            <h2>{statusLabel(focusPurchase.status)}</h2>
            <p>{t('credits_refund_state_body')}</p>
          </section>
        )}
        {focusPurchase && focusFailed && (
          <p role="alert" className="error">
            {statusLabel(focusPurchase.status)}
          </p>
        )}
        {checkoutError && (
          <p role="alert" className="error">
            {checkoutError}
          </p>
        )}

        <section aria-labelledby="credits-packs-heading">
          <h2 id="credits-packs-heading">{t('credits_packs_title')}</h2>
          {markets.length > 0 ? (
            <label>
              {t('credits_market')}
              <select value={marketId} onChange={(event) => setMarketId(event.target.value)}>
                {markets.map((market) => (
                  <option key={market.id} value={market.id}>
                    {market.city} — {market.country_code}
                  </option>
                ))}
              </select>
            </label>
          ) : (
            <p className="notice">{t('credits_market_none')}</p>
          )}
          {packsLoading && <p>{t('credits_loading')}</p>}
          {packsError && (
            <p role="alert" className="error">
              {packsError}
            </p>
          )}
          {!packsLoading && !packsError && packsUnavailable && (
            <p className="notice">{t('credits_disabled')}</p>
          )}
          {packs.length > 0 && (
            <div className="credits-table-wrap">
              <table className="credits-table">
                <caption>{t('credits_packs_title')}</caption>
                <thead>
                  <tr>
                    <th scope="col">{t('credits_pack_credits')}</th>
                    <th scope="col">{t('credits_pack_price')}</th>
                    <th scope="col">{t('credits_pack_validity')}</th>
                    {!packInfo?.tax_display && <th scope="col">{t('credits_pack_tax')}</th>}
                    <th scope="col">{t('credits_pack_version')}</th>
                    <th scope="col">
                      <span className="visually-hidden">{t('credits_pack_buy')}</span>
                    </th>
                  </tr>
                </thead>
                <tbody>
                  {packs.map((pack) => {
                    const disabled = !packInfo?.checkout_available || !phoneReady
                    const selected = pack.offer_id === selectedPackId
                    return (
                      <tr key={pack.offer_id} className={selected ? 'credits-pack-selected' : undefined}>
                        <td>{pack.credits}</td>
                        <td>{formatMoney(locale, pack.price_minor, pack.currency)}</td>
                        <td>
                          {pack.validity_months === 1
                            ? t('credits_validity_month', { months: pack.validity_months })
                            : t('credits_validity_months', { months: pack.validity_months })}
                        </td>
                        {!packInfo?.tax_display && <td>{taxLabel(pack.tax_treatment)}</td>}
                        <td>{pack.version}</td>
                        <td>
                          <button
                            type="button"
                            ref={selected ? selectedBuyRef : undefined}
                            onClick={() => void handleBuy(pack)}
                            disabled={disabled || buying !== null}
                            aria-describedby={disabled ? `pack-disabled-${pack.offer_id}` : undefined}
                          >
                            {buying === pack.offer_id ? t('credits_buying') : t('credits_pack_buy')}
                          </button>
                          {disabled && (
                            <span id={`pack-disabled-${pack.offer_id}`} className="muted">
                              {t('credits_buy_disabled')}
                            </span>
                          )}
                        </td>
                      </tr>
                    )
                  })}
                </tbody>
              </table>
            </div>
          )}
          {packInfo?.tax_display && (
            <p role="note" className="notice">
              {packInfo.tax_display}
            </p>
          )}
          {selectedMarket && packsUnavailable && (
            <p className="muted">{t('credits_market_unavailable')}</p>
          )}
          <p className="muted">
            <a href={`/${locale}/legal/refund-and-withdrawal`}>{t('credits_refund_policy_link')}</a>{' '}
            <a href="/en/pricing">{t('credits_pricing_link')}</a>
          </p>
        </section>

        {loading && <p>{t('credits_loading')}</p>}
        {loadError && (
          <p role="alert" className="error">
            {loadError} <button type="button" onClick={() => void loadCredits()}>{t('credits_retry')}</button>
          </p>
        )}

        <section aria-labelledby="credits-promo-heading">
          <h2 id="credits-promo-heading">{t('credits_promo_title')}</h2>
          <form className="auth-form-body" onSubmit={(event) => void handlePromoSubmit(event)}>
            <label>
              {t('credits_promo_label')}
              <input
                type="text"
                name="promo_code"
                value={promoCode}
                onChange={(event) => setPromoCode(event.target.value)}
                autoComplete="off"
                maxLength={64}
                aria-describedby="credits-promo-helper"
                disabled={promoSubmitting}
              />
            </label>
            <p id="credits-promo-helper" className="muted">
              {t('credits_promo_helper')}
            </p>
            <button type="submit" disabled={promoSubmitting}>
              {promoSubmitting ? t('credits_promo_submitting') : t('credits_promo_submit')}
            </button>
          </form>
          <div aria-live="polite">
            {promoSuccess && (
              <p role="status" className="notice">
                {t('credits_promo_success', {
                  credits: promoSuccess.credits,
                  expires: formatDateTime(promoSuccess.expiresAt),
                })}
              </p>
            )}
          </div>
          {promoError && (
            <p role="alert" className="error">
              {promoError}
            </p>
          )}
        </section>

        <section aria-labelledby="credits-balance-heading">
          <h2 id="credits-balance-heading">{t('credits_balance_title')}</h2>
          <dl>
            <dt>{t('credits_available')}</dt>
            <dd>{balance?.available ?? 0}</dd>
            <dt>{t('credits_reserved')}</dt>
            <dd>{balance?.reserved ?? 0}</dd>
            <dt>{t('credits_held')}</dt>
            <dd>{balance?.held ?? 0}</dd>
          </dl>
          <h3>{t('credits_lots_title')}</h3>
          {balance && balance.lots.length === 0 && <p className="muted">{t('credits_lots_empty')}</p>}
          {balance && balance.lots.length > 0 && (
            <div className="credits-table-wrap">
              <table className="credits-table">
                <caption>{t('credits_lots_title')}</caption>
                <thead>
                  <tr>
                    <th scope="col">{t('credits_lot_source')}</th>
                    <th scope="col">{t('credits_lot_granted')}</th>
                    <th scope="col">{t('credits_lot_available')}</th>
                    <th scope="col">{t('credits_lot_reserved')}</th>
                    <th scope="col">{t('credits_held')}</th>
                    <th scope="col">{t('credits_lot_expiry')}</th>
                    <th scope="col">{t('credits_lot_state')}</th>
                  </tr>
                </thead>
                <tbody>
                  {balance.lots.map((lot) => (
                    <tr key={lot.id}>
                      <td>{sourceLabel(lot.source)}</td>
                      <td>{lot.credits_granted}</td>
                      <td>{lot.available}</td>
                      <td>{lot.reserved}</td>
                      <td>{lot.held ?? 0}</td>
                      <td>{formatInZone(locale, lot.expires_at, lot.market_timezone)}</td>
                      <td>{lotStateLabel(lot.state)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </section>

        <section aria-labelledby="credits-purchases-heading">
          <h2 id="credits-purchases-heading">{t('credits_purchases_title')}</h2>
          {purchases.length === 0 && <p className="muted">{t('credits_purchases_empty')}</p>}
          {purchases.length > 0 && (
            <div className="credits-table-wrap">
              <table className="credits-table">
                <caption>{t('credits_purchases_title')}</caption>
                <thead>
                  <tr>
                    <th scope="col">{t('credits_purchase_pack')}</th>
                    <th scope="col">{t('credits_purchase_status')}</th>
                    <th scope="col">{t('credits_purchase_amount')}</th>
                    <th scope="col">{t('credits_purchase_tax')}</th>
                    <th scope="col">{t('credits_purchase_refunded')}</th>
                    <th scope="col">{t('credits_purchase_date')}</th>
                    <th scope="col">{t('credits_purchase_receipt_or_invoice')}</th>
                  </tr>
                </thead>
                <tbody>
                  {purchases.map((purchase) => (
                    <tr key={purchase.id}>
                      <td>
                        {purchase.offer_id} — {purchase.credits} {t('credits_pack_credits')},{' '}
                        {purchase.validity_months === 1
                          ? t('credits_validity_month', { months: purchase.validity_months })
                          : t('credits_validity_months', { months: purchase.validity_months })}{' '}
                        — {formatMoney(locale, purchase.price_minor, purchase.currency)}
                      </td>
                      <td>{statusLabel(purchase.status)}</td>
                      <td>
                        {formatMoney(locale, purchase.amount_total_minor ?? purchase.price_minor, purchase.currency)}
                      </td>
                      <td>
                        {purchase.amount_tax_minor !== undefined
                          ? formatMoney(locale, purchase.amount_tax_minor, purchase.currency)
                          : '—'}
                      </td>
                      <td>{formatMoney(locale, purchase.refunded_amount_minor, purchase.currency)}</td>
                      <td>{formatDateTime(purchase.created_at)}</td>
                      <td>
                        {purchase.receipt_url || purchase.invoice_url ? (
                          <>
                            {purchase.receipt_url && (
                              <a href={purchase.receipt_url} target="_blank" rel="noreferrer">
                                {t('credits_purchase_receipt_link')}
                              </a>
                            )}
                            {purchase.receipt_url && purchase.invoice_url && ' / '}
                            {purchase.invoice_url && (
                              <a href={purchase.invoice_url} target="_blank" rel="noreferrer">
                                {t('credits_purchase_invoice_link')}
                              </a>
                            )}
                          </>
                        ) : (
                          '—'
                        )}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </section>

        {balance?.withdrawals_available && (
          <section aria-labelledby="credits-withdrawals-heading">
            <h2 id="credits-withdrawals-heading">{t('credits_withdrawal_title')}</h2>
            {withdrawalError && (
              <p role="alert" className="error">
                {withdrawalError}
              </p>
            )}
            {withdrawals.length === 0 && <p className="muted">{t('credits_withdrawal_empty')}</p>}
            {withdrawals.length > 0 && (
              <div className="credits-table-wrap">
                <table className="credits-table">
                  <caption>{t('credits_withdrawal_title')}</caption>
                  <thead>
                    <tr>
                      <th scope="col">{t('credits_withdrawal_reference')}</th>
                      <th scope="col">{t('credits_withdrawal_purchase')}</th>
                      <th scope="col">{t('credits_withdrawal_status')}</th>
                      <th scope="col">{t('credits_withdrawal_refund_status')}</th>
                      <th scope="col">{t('credits_withdrawal_amount')}</th>
                      <th scope="col">{t('credits_withdrawal_requested')}</th>
                      <th scope="col">{t('credits_withdrawal_policy')}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {withdrawals.map((request) => (
                      <tr key={request.id}>
                        <td>{request.receipt_reference}</td>
                        <td>{request.purchase_id}</td>
                        <td>{withdrawalStatusLabel(request.status)}</td>
                        <td>{withdrawalRefundStatusLabel(request.provider_refund_status)}</td>
                        <td>{withdrawalAmountLabel(request)}</td>
                        <td>{formatDateTime(request.requested_at)}</td>
                        <td>{request.policy_version}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
            {purchases
              .filter(
                (purchase) =>
                  (purchase.status === 'paid' || purchase.status === 'partially_refunded') &&
                  !withdrawals.some(
                    (request) =>
                      request.purchase_id === purchase.id && request.status !== 'rejected',
                  ),
              )
              .map((purchase) => (
                <p key={`withdrawal-${purchase.id}`}>
                  <button
                    type="button"
                    onClick={() => void handleWithdrawal(purchase)}
                    disabled={withdrawing !== null}
                    aria-label={t('credits_withdrawal_request_for', {
                      offer: purchase.offer_id,
                      purchase: purchase.id,
                    })}
                  >
                    {withdrawing === purchase.id
                      ? t('credits_withdrawal_requesting')
                      : t('credits_withdrawal_request')}
                  </button>{' '}
                  {purchase.offer_id}
                </p>
              ))}
          </section>
        )}

        <section aria-labelledby="credits-ledger-heading">
          <h2 id="credits-ledger-heading">{t('credits_ledger_title')}</h2>
          {ledger.length === 0 && <p className="muted">{t('credits_ledger_empty')}</p>}
          {ledger.length > 0 && (
            <div className="credits-table-wrap">
              <table className="credits-table">
                <caption>{t('credits_ledger_title')}</caption>
                <thead>
                  <tr>
                    <th scope="col">{t('credits_ledger_kind')}</th>
                    <th scope="col">{t('credits_ledger_credits')}</th>
                    <th scope="col">{t('credits_ledger_lot')}</th>
                    <th scope="col">{t('credits_ledger_reference')}</th>
                    <th scope="col">{t('credits_ledger_time')}</th>
                  </tr>
                </thead>
                <tbody>
                  {ledger.map((entry) => (
                    <tr key={entry.id}>
                      <td>{ledgerKindLabel(entry.kind)}</td>
                      <td>{entry.credits}</td>
                      <td>{entry.lot_id}</td>
                      <td>{entry.purchase_id ?? entry.request_id ?? entry.reservation_id ?? '—'}</td>
                      <td>{formatDateTime(entry.created_at)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
          {ledgerCursor && (
            <button type="button" onClick={() => void handleMoreLedger()}>
              {t('credits_ledger_load_more')}
            </button>
          )}
        </section>
      </div>
    </div>
  )
}
