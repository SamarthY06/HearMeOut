import { api, type PaymentRow } from '../api';
import { useAsync } from '../lib/hooks';
import { Empty, ErrorBox, Spinner } from '../components/ui';

function rupees(paise: number): string {
  const r = paise / 100;
  const s = r.toLocaleString('en-IN', { minimumFractionDigits: r % 1 === 0 ? 0 : 2, maximumFractionDigits: 2 });
  return `₹${s}`;
}

export function Payments() {
  const { data, loading, error, reload } = useAsync(() => api.payments(), []);
  const payments: PaymentRow[] = data?.payments ?? [];
  const paid = payments.filter((p) => p.status === 'paid');
  const total = paid.reduce((sum, p) => sum + p.amount_paise, 0);

  const copy = (text: string) => {
    if (text) navigator.clipboard?.writeText(text).catch(() => {});
  };

  return (
    <div className="page">
      <header className="page-head">
        <h1>Payments</h1>
        <div className="head-actions">
          {paid.length > 0 ? (
            <span className="muted small">
              {paid.length} paid · {rupees(total)} collected
            </span>
          ) : null}
          <button className="ghost" onClick={reload}>
            Refresh
          </button>
        </div>
      </header>

      <p className="muted small" style={{ marginTop: -8 }}>
        Wallet top-ups (money in). A <strong>paid</strong> row means the Razorpay webhook credited the wallet.
        Cross-check the payment id in your Razorpay dashboard.
      </p>

      {error ? <ErrorBox message={error} /> : null}
      {loading ? <Spinner /> : null}

      {payments.length > 0 ? (
        <div className="table-wrap">
          <table className="table">
            <thead>
              <tr>
                <th>User</th>
                <th className="num">Amount</th>
                <th>Status</th>
                <th>Razorpay payment</th>
                <th>When</th>
              </tr>
            </thead>
            <tbody>
              {payments.map((p) => (
                <tr key={p.id}>
                  <td>{p.alias || <span className="muted">unknown</span>}</td>
                  <td className="num strong">{rupees(p.amount_paise)}</td>
                  <td>
                    <span className={`tag ${p.status === 'paid' ? 'ok' : p.status === 'failed' ? 'sev3' : ''}`}>
                      {p.status}
                    </span>
                  </td>
                  <td>
                    {p.razorpay_payment_id ? (
                      <button className="link mono" title="Copy payment id" onClick={() => copy(p.razorpay_payment_id)}>
                        {p.razorpay_payment_id}
                      </button>
                    ) : (
                      <span className="muted small mono">{p.razorpay_order_id || '—'}</span>
                    )}
                  </td>
                  <td className="muted small">{new Date(p.created_at).toLocaleString()}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : null}

      {!loading && payments.length === 0 ? <Empty>No payments yet.</Empty> : null}
    </div>
  );
}
