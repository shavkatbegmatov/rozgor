import { useCallback, useEffect, useRef, useState } from 'react';
import { useApi } from '../../api/ApiContext';
import { unwrap } from '../../api/errors';
import { startLoginFlow, type LoginFlow, type LoginState } from './loginFlow';

/** React binding for the login state machine. `start()` (re)starts with a fresh link. */
export function useLoginFlow() {
  const { client } = useApi();
  const [state, setState] = useState<LoginState | null>(null);
  const flow = useRef<LoginFlow | null>(null);

  const start = useCallback(() => {
    flow.current?.cancel();
    flow.current = startLoginFlow({
      createLink: async () => unwrap(await client.POST('/api/v1/auth/login-links')),
      poll: async (pollToken) => unwrap(await client.POST('/api/v1/auth/login-links/poll', { body: { pollToken } })),
      onChange: setState,
    });
  }, [client]);

  useEffect(() => () => flow.current?.cancel(), []);

  return { state, start };
}
