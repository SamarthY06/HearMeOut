import { useState } from 'react';
import { Link, useParams } from 'react-router-dom';
import { api, ApiError, type SessionDetail as Detail } from '../api';
import { useAsync } from '../lib/hooks';
import { Empty, ErrorBox, SeverityTag, Spinner, StatusBadge } from '../components/ui';

const ACTION_LABEL: Record<string, string> = {
  allow: 'allowed',
  redact: 'redacted',
  warn: 'warned',
  terminate: 'auto-disconnected',
  crisis: 'crisis support',
};

export function SessionDetail() {
  const { id = '' } = useParams();
  const { data, loading, error, reload } = useAsync(() => api.sessionDetail(id), [id]);
  const [msg, setMsg] = useState('');

  const act = async (fn: () => Promise<unknown>, label: string) => {
    setMsg('');
    try {
      await fn();
      setMsg(`${label} ✓`);
      reload();
    } catch (e) {
      setMsg(e instanceof ApiError ? e.message : 'Action failed');
    }
  };

  const d: Detail | null = data;
  // AI sessions (and any with no content) return these as null, not []. Guard so
  // .length / .map never crash the whole page.
  const messages = d?.messages ?? [];
  const transcripts = d?.transcripts ?? [];
  const verdicts = d?.verdicts ?? [];
  const flags = d?.flags ?? [];

  return (
    <div className="page">
      <header className="page-head">
        <div>
          <Link to="/sessions" className="back">
            ← Sessions
          </Link>
          <h1>Conversation</h1>
        </div>
        <button className="ghost" onClick={reload}>
          Refresh
        </button>
      </header>

      {error ? <ErrorBox message={error} /> : null}
      {loading || !d ? (
        <Spinner />
      ) : (
        <div className="detail-grid">
          <div className="detail-main">
            <section className="card">
              <div className="meta">
                <div>
                  <b>{d.session.seeker_alias}</b> <span className="muted">(seeker)</span> ↔ <b>{d.session.listener_alias}</b>{' '}
                  <span className="muted">(listener)</span>
                </div>
                <div className="muted small">
                  {d.session.mode} · <StatusBadge status={d.session.status} />
                </div>
                {d.session.intent ? <div className="intent">Intent: “{d.session.intent}”</div> : null}
              </div>
            </section>

            {messages.length > 0 ? (
              <section className="card">
                <div className="card-head">
                  <h2>Chat</h2>
                  <span className="lock" title="Stored encrypted at rest; decrypted for this audited view">
                    🔒 decrypted · audited
                  </span>
                </div>
                <div className="chat">
                  {messages.map((m) => (
                    <div className={`bubble ${m.sender_id === d.session.seeker_id ? 'left' : 'right'}`} key={m.id}>
                      <div className="bubble-meta">
                        {m.sender_alias} · {new Date(m.sent_at).toLocaleTimeString()}
                      </div>
                      <div className="bubble-body">{m.body}</div>
                    </div>
                  ))}
                </div>
              </section>
            ) : null}

            {transcripts.length > 0 ? (
              <section className="card">
                <div className="card-head">
                  <h2>Call transcript</h2>
                  <span className="lock">🔒 decrypted · audited</span>
                </div>
                <div className="chat">
                  {transcripts.map((s) => (
                    <div className={`bubble ${s.speaker_role === 'listener' ? 'right' : 'left'}`} key={s.id}>
                      <div className="bubble-meta">
                        {s.speaker_alias || s.speaker_role} · {s.speaker_role}
                        {typeof s.start_ms === 'number' ? ` · ${Math.round(s.start_ms / 1000)}s` : ''}
                      </div>
                      <div className="bubble-body">{s.text}</div>
                    </div>
                  ))}
                </div>
              </section>
            ) : null}

            {messages.length === 0 && transcripts.length === 0 ? (
              <section className="card">
                <Empty>No conversation content yet (call not started or transcription off).</Empty>
              </section>
            ) : null}
          </div>

          <aside className="detail-side">
            <section className="card">
              <div className="card-head">
                <h2>Actions</h2>
              </div>
              <div className="action-col">
                <button onClick={() => act(() => api.verifyListener(d.session.listener_id), 'Listener verified')}>Verify listener</button>
                <button onClick={() => act(() => api.rejectListener(d.session.listener_id), 'Listener rejected')}>Reject listener</button>
                <button className="danger" onClick={() => act(() => api.suspendAccount(d.session.seeker_id), 'Seeker suspended')}>
                  Suspend seeker
                </button>
                <button className="danger" onClick={() => act(() => api.suspendAccount(d.session.listener_id), 'Listener suspended')}>
                  Suspend listener
                </button>
                <button className="ghost" onClick={() => act(() => api.unsuspendAccount(d.session.seeker_id), 'Seeker reinstated')}>
                  Unsuspend seeker
                </button>
                <button className="ghost" onClick={() => act(() => api.unsuspendAccount(d.session.listener_id), 'Listener reinstated')}>
                  Unsuspend listener
                </button>
              </div>
              {msg ? <div className="hint">{msg}</div> : null}
            </section>

            <section className="card">
              <div className="card-head">
                <h2>AI safety timeline</h2>
              </div>
              {verdicts.length === 0 ? (
                <Empty>No safety verdicts recorded.</Empty>
              ) : (
                <ul className="timeline">
                  {verdicts.map((v) => (
                    <li key={v.id} className={`tl sev${Math.min(v.severity, 3)}`}>
                      <div className="tl-top">
                        <SeverityTag severity={v.severity} label={ACTION_LABEL[v.action] ?? v.action} />
                        <span className="muted small">{v.source}</span>
                      </div>
                      <div className="tl-cats">{(v.categories ?? []).length ? (v.categories ?? []).join(', ') : 'no categories'}</div>
                      {v.rationale ? <div className="muted small">{v.rationale}</div> : null}
                      <div className="muted xsmall">
                        {v.model} · {new Date(v.created_at).toLocaleString()}
                      </div>
                    </li>
                  ))}
                </ul>
              )}
            </section>

            {flags.length > 0 ? (
              <section className="card">
                <div className="card-head">
                  <h2>Flags</h2>
                </div>
                <div className="flag-list">
                  {flags.map((f) => (
                    <div className="flag-row" key={f.id}>
                      <span className={`tag sev${Math.min(f.severity, 3)}`}>{f.category}</span>
                      <span className="muted small">
                        {f.source} · {f.rule}
                      </span>
                      {!f.resolved ? (
                        <button className="link" onClick={() => act(() => api.resolveFlag(f.id), 'Flag resolved')}>
                          Resolve
                        </button>
                      ) : (
                        <span className="muted small">resolved</span>
                      )}
                    </div>
                  ))}
                </div>
              </section>
            ) : null}
          </aside>
        </div>
      )}
    </div>
  );
}
