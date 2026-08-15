import { useState } from 'react';
import { api, type PendingPayout } from '../api';
import { useAsync } from '../lib/hooks';
import { Empty, ErrorBox, Spinner } from '../components/ui';

// Paise -> "₹1,234.50" (drops the .00 for whole rupees).
function rupees(paise: number): string {
  const r = paise / 100;
  const s = r.toLocaleString('en-IN', { minimumFractionDigits: r % 1 === 0 ? 0 : 2, maximumFractionDigits: 2 });
  return `₹${s}`;
}

export function Payouts() {
  const { data, loading, error, reload } = useAsync(() => api.payouts(), []);
  const [busy, setBusy] = useState<string | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);
  const payouts: PendingPayout[] = data?.payouts ?? [];
  const total = payouts.reduce((sum, p) => sum + p.amount_paise, 0);

  const copy = (text: string) => {
    navigator.clipboard?.writeText(text).catch(() => {});
  };

  const markPaid = async (p: PendingPayout) => {
    if (!window.confirm(`Mark ${rupees(p.amount_paise)} to ${p.upi_id} as PAID?\n\nOnly do this after you have actually sent the money.`)) return;
    const reference = window.prompt('UPI reference / UTR (optional, for your records):') ?? '';
    setBusy(p.id);
    setActionError(null);
    try {
      await api.markPayoutPaid(p.id, reference.trim());
      reload();
    } catch (e) {
      setActionError(e instanceof Error ? e.message : 'could not mark paid');
    } finally {
      setBusy(null);
    }
  };

  const refund = async (p: PendingPayout) => {
    const reason = window.prompt(`Refund ${rupees(p.amount_paise)} back to ${p.listener_alias || 'this listener'}'s wallet?\n\nReason (e.g. wrong UPI):`);
    if (reason === null) return;
    setBusy(p.id);
    setActionError(null);
    try {
      await api.refundPayout(p.id, reason.trim());
      reload();
    } catch (e) {
      setActionError(e instanceof Error ? e.message : 'could not refund');
    } finally {
      setBusy(null);
    }
  };

  return (
    <div className="page">
      <header className="page-head">
        <h1>Payouts</h1>
        <div className="head-actions">
          {payouts.length > 0 ? (
            <span className="muted small">
              {payouts.length} pending · {rupees(total)} to pay
            </span>
          ) : null}
          <button className="ghost" onClick={reload}>
            Refresh
          </button>
        </div>
      </header>

      <p className="muted small" style={{ marginTop: -8 }}>
        Pay each listener the amount shown to their UPI ID using any UPI app, then click{' '}
        <strong>Mark paid</strong>. Use <strong>Refund</strong> to return the money to their wallet if you can't pay it.
      </p>

      {error ? <ErrorBox message={error} /> : null}
      {actionError ? <ErrorBox message={actionError} /> : null}
      {loading ? <Spinner /> : null}

      {payouts.length > 0 ? (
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
              {payouts.map((p) => (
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
                    <button className="primary sm" disabled={busy === p.id} onClick={() => markPaid(p)}>
                      Mark paid
                    </button>
                    <button className="ghost sm" disabled={busy === p.id} onClick={() => refund(p)}>
                      Refund
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : null}

      {!loading && payouts.length === 0 ? <Empty>No pending payouts. Everyone is paid up.</Empty> : null}
    </div>
  );
}
