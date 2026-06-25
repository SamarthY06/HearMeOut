import { useCallback, useEffect, useState } from 'react';

// useAsync runs an async fetcher and tracks loading/data/error with a reload().
export function useAsync<T>(
  fn: () => Promise<T>,
  deps: unknown[],
): { data: T | null; loading: boolean; error: string | null; reload: () => void } {
  const [data, setData] = useState<T | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const memo = useCallback(fn, deps); // eslint-disable-line react-hooks/exhaustive-deps

  const reload = useCallback(() => {
    setLoading(true);
    setError(null);
    memo()
      .then((d) => setData(d))
      .catch((e) => setError(e instanceof Error ? e.message : 'Failed to load'))
      .finally(() => setLoading(false));
  }, [memo]);

  useEffect(() => {
    reload();
  }, [reload]);

  return { data, loading, error, reload };
}
