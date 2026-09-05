import { useState } from 'react';
import { api, type PendingPayout, type EarningOwed } from '../api';
import { useAsync } from '../lib/hooks';
import { Empty, ErrorBox, Spinner } from '../components/ui';

// Paise -> "₹1,234.50" (drops the .00 for whole rupees).
function rupees(paise: number): string {
  const r = paise / 100;
  const s = r.toLocaleString('en-IN', { minimumFractionDigits: r % 1 === 0 ? 0 : 2, maximumFractionDigits: 2 });
  return `₹${s}`;
}

export function Payouts() {
  const pending = useAsync(() => api.payouts(), []);
  const earnings = useAsync(() => api.earnings(), []);
  const [busy, setBusy] = useState<string | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);

  const pendingRows: PendingPayout[] = pending.data?.payouts ?? [];
  const owedRows: EarningOwed[] = earnings.data?.earnings ?? [];
  const owedTotal = owedRows.reduce((s, e) => s + e.withdrawable_paise, 0);
  const pendingTotal = pendingRows.reduce((s, p) => s + p.amount_paise, 0);

  const reloadAll = () => {
    pending.reload();
    earnings.reload();
  };
  const copy = (text: string) => {
    if (text) navigator.clipboard?.writeText(text).catch(() => {});
  };
  const run = async (key: string, fn: () => Promise<unknown>) => {
    setBusy(key);
    setActionError(null);
    try {
      await fn();
      reloadAll();
    } catch (e) {
      setActionError(e instanceof Error ? e.message : 'action failed');
    } finally {
      setBusy(null);
    }
  };

  // Pay a listener their un-requested earnings (you send the UPI first, then record it).
  const payEarnings = (e: EarningOwed) => {
    if (!e.upi_id) return;
    if (!window.confirm(`Mark ${rupees(e.withdrawable_paise)} to ${e.upi_id} as PAID?\n\nOnly after you have actually sent the money.`)) return;
    const reference = window.prompt('UPI reference / UTR (optional):') ?? '';
    run('e:' + e.listener_id, () => api.payEarnings(e.listener_id, reference.trim()));
  };
  const markPaid = (p: PendingPayout) => {
    if (!window.confirm(`Mark ${rupees(p.amount_paise)} to ${p.upi_id} as PAID?\n\nOnly after you have actually sent the money.`)) return;
    const reference = window.prompt('UPI reference / UTR (optional):') ?? '';
    run('p:' + p.id, () => api.markPayoutPaid(p.id, reference.trim()));
  };
  const refund = (p: PendingPayout) => {
    const reason = window.prompt(`Refund ${rupees(p.amount_paise)} back to ${p.listener_alias || 'this listener'}'s wallet?\n\nReason:`);
    if (reason === null) return;
    run('p:' + p.id, () => api.refundPayout(p.id, reason.trim()));
  };

  const loading = pending.loading || earnings.loading;
  const error = pending.error || earnings.error;

  return (
    <div className="page">
      <header className="page-head">
        <h1>Payouts</h1>
        <button className="ghost" onClick={reloadAll}>
          Refresh
        </button>
      </header>

      <p className="muted small" style={{ marginTop: -8 }}>
        Pay each listener the amount shown to their UPI ID with any UPI app, then hit <strong>Mark paid</strong>.
        You decide when to pay; there's no automatic transfer.
      </p>

      {error ? <ErrorBox message={error} /> : null}
      {actionError ? <ErrorBox message={actionError} /> : null}
      {loading ? <Spinner /> : null}

      {/* --- Earnings owed (you decide when to pay these) --- */}
      <h2 className="subhead">
        Earnings owed{owedRows.length > 0 ? <span className="muted small"> · {owedRows.length} listeners · {rupees(owedTotal)}</span> : null}
      </h2>
      {owedRows.length > 0 ? (
        <div className="table-wrap">
          <table className="table">
            <thead>
              <tr>
                <th>Listener</th>
                <th>UPI ID</th>
                <th className="num">Owed</th>
                <th className="actions-col">Action</th>
              </tr>
            </thead>
            <tbody>
              {owedRows.map((e) => (
                <tr key={e.listener_id}>
                  <td>{e.alias || <span className="muted">unknown</span>}</td>
                  <td>
                    {e.upi_id ? (
                      <button className="link mono" title="Copy UPI ID" onClick={() => copy(e.upi_id)}>
                        {e.upi_id}
                      </button>
                    ) : (
                      <span className="tag sev3">no UPI yet</span>
                    )}
                  </td>
                  <td className="num strong">{rupees(e.withdrawable_paise)}</td>
                  <td className="actions-col">
                    <button
                      className="primary sm"
                      disabled={!e.upi_id || busy === 'e:' + e.listener_id}
                      title={e.upi_id ? '' : 'listener has not added a UPI'}
                      onClick={() => payEarnings(e)}
                    >
                      Mark paid
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : !loading ? (
        <Empty>No unpaid earnings right now.</Empty>
      ) : null}

      {/* --- Pending requests (listener tapped Withdraw) --- */}
      <h2 className="subhead" style={{ marginTop: 28 }}>
        Withdrawal requests{pendingRows.length > 0 ? <span className="muted small"> · {pendingRows.length} · {rupees(pendingTotal)}</span> : null}
      </h2>
      {pendingRows.length > 0 ? (
        <div className="table-wrap">
          <table className="table">
            <thead>
              <tr>
                <th>Listener</th>
                <th>UPI ID</th>
                <th className="num">Amount</th>
                <th>Requested</th>
                <th className="actions-col">Action</th>
              </tr>
            </thead>
            <tbody>
              {pendingRows.map((p) => (
                <tr key={p.id}>
                  <td>{p.listener_alias || <span className="muted">unknown</span>}</td>
                  <td>
                    <button className="link mono" title="Copy UPI ID" onClick={() => copy(p.upi_id)}>
                      {p.upi_id}
                    </button>
                  </td>
                  <td className="num strong">{rupees(p.amount_paise)}</td>
                  <td className="muted small">{new Date(p.created_at).toLocaleString()}</td>
                  <td className="actions-col">
                    <button className="primary sm" disabled={busy === 'p:' + p.id} onClick={() => markPaid(p)}>
                      Mark paid
                    </button>
                    <button className="ghost sm" disabled={busy === 'p:' + p.id} onClick={() => refund(p)}>
                      Refund
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : !loading ? (
        <Empty>No withdrawal requests.</Empty>
      ) : null}
    </div>
  );
}
