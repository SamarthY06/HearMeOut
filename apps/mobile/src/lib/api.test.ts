import { api, ApiRequestError, configureAuth } from './api';
import type { Tokens } from './types';

function jsonResponse(status: number, body: unknown): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    text: async () => JSON.stringify(body),
    json: async () => body,
  } as Response;
}

describe('api client', () => {
  afterEach(() => {
    jest.restoreAllMocks();
  });

  it('posts OTP requests without auth', async () => {
    const fetchMock = jest
      .spyOn(global, 'fetch')
      .mockResolvedValue(jsonResponse(202, { status: 'otp_sent' }));

    await api.requestOtp('+919812345678');

    const [url, init] = fetchMock.mock.calls[0];
    expect(String(url)).toContain('/v1/auth/otp/request');
    expect(init?.method).toBe('POST');
    expect((init?.headers as Record<string, string>).Authorization).toBeUndefined();
  });

  it('maps non-2xx into ApiRequestError with the server code', async () => {
    jest
      .spyOn(global, 'fetch')
      .mockResolvedValue(
        jsonResponse(503, { error: { code: 'no_listeners', message: 'none free' } }),
      );

    await expect(api.requestSession('chat')).rejects.toMatchObject({
      name: 'ApiRequestError',
      code: 'no_listeners',
      status: 503,
    });
  });

  it('refreshes once on 401 then retries the original request', async () => {
    let current: Tokens = { access_token: 'old', refresh_token: 'r1' };
    configureAuth({
      getTokens: () => current,
      setTokens: (t) => {
        current = t;
      },
      onAuthExpired: () => undefined,
    });

    const fetchMock = jest
      .spyOn(global, 'fetch')
      // 1) original request -> 401
      .mockResolvedValueOnce(jsonResponse(401, { error: { code: 'invalid_token', message: 'x' } }))
      // 2) refresh -> new tokens
      .mockResolvedValueOnce(
        jsonResponse(200, { tokens: { access_token: 'new', refresh_token: 'r2' } }),
      )
      // 3) retry -> success
      .mockResolvedValueOnce(jsonResponse(200, { account: { id: '1', role: 'seeker', alias: 'A' } }));

    const res = await api.me();

    expect(res.account.id).toBe('1');
    expect(fetchMock).toHaveBeenCalledTimes(3);
    expect(current.access_token).toBe('new');
    // retried request used the refreshed token
    const retryInit = fetchMock.mock.calls[2][1];
    expect((retryInit?.headers as Record<string, string>).Authorization).toBe('Bearer new');
  });

  it('throws ApiRequestError type guard works', () => {
    const e = new ApiRequestError(400, 'bad', 'nope');
    expect(e).toBeInstanceOf(ApiRequestError);
    expect(e.code).toBe('bad');
  });
});
