# Abuse response

This stage provides audited, reversible containment plus the existing durable call/credit
caps and kill switch. It does not provide a new security boundary or distributed limits.

1. **Assess and preserve.** Record request IDs, safe outcome/status categories, time
   window and observed abuse category. Do not copy transcript/card text, emails, tokens,
   provider payloads or secrets into tickets. Do not delete evidence.
2. **Stop the most harmful path first.**
   - Dialing: [incident-kill-switch.md](incident-kill-switch.md)
     (`insteadly-calls disable`, then `cancel-active`).
   - One user: restrict `calls` and/or `checkout` with the privacy-admin CLI
     (`insteadly-support restrict ...`; see [support-access.md](support-access.md)).
   - Destruction: add a `retention_holds` row before any retention/deletion action.
   - Support access: revoke grants/operators; see [support-access.md](support-access.md).
3. **Contain per user.** Restriction is audited and reversible; expiry/`release` restores
   eligibility. A restriction only defers/blocks new calls and new credit checkouts; it
   does not rewrite existing requests, balances or ledger entries.
4. **Owner-only account steps.** Session/account revocation uses the existing Stage 2
   account-deletion/provider path or a production owner action. Provider suspension,
   phone-number rotation, Firebase identity action and customer communication are owner
   actions not performed by this repository.
5. **Recover.** Release the restriction/hold when resolved, re-enable dialing only after
   the owner clears the cause, and record actor/reason. Review metrics/log queries from
   [logs-metrics-alerts.md](logs-metrics-alerts.md) and the append-only support audit.

Evidence and actions are content-free. The production incident channel, on-call owner
and escalation contacts remain open owner gates.
