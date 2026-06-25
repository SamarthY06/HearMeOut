export function Spinner({ label = 'Loading...' }: { label?: string }) {
  return <div className="spinner">{label}</div>;
}

export function StatusBadge({ status }: { status: string }) {
  return <span className={`status ${status}`}>{status}</span>;
}

export function SeverityTag({ severity, label }: { severity: number; label: string }) {
  return <span className={`tag sev${Math.min(severity, 3)}`}>{label}</span>;
}

export function Empty({ children }: { children: React.ReactNode }) {
  return <p className="muted empty">{children}</p>;
}

export function ErrorBox({ message }: { message: string }) {
  return <div className="error">{message}</div>;
}

// initials renders an avatar bubble from an alias.
export function Avatar({ alias }: { alias: string }) {
  return <div className="avatar">{(alias || '?').charAt(0).toUpperCase()}</div>;
}
