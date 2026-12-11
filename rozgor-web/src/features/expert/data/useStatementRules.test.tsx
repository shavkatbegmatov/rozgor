import { describe, expect, it } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { useLogout } from '../../../api/queries';
import type { FetchLike } from '../../../api/client';
import { recordingMock, renderWithApp } from '../../../test/render';
import { statementRuleKeys, useStatementRuleActions, useStatementRules } from './useStatementRules';

/**
 * The saved note rules live in the query cache only: a write lands there from the server's answer,
 * nothing reaches browser storage, and logout drops them with the rest of the user's data.
 */
function Rules({ hid }: { hid: number }) {
  const rules = useStatementRules(hid);
  const actions = useStatementRuleActions(hid);
  return (
    <>
      <p>{rules.data ? `rules:${rules.data.length}` : 'none'}</p>
      <button type="button" onClick={() => void actions.save({ kind: 'expense', match: 'exact', text: 'Sinov doʻkoni', categoryId: null, transferAccountId: null }).catch(() => null)}>
        {'save-bad'}
      </button>
    </>
  );
}

function Probe({ hid }: { hid: number }) {
  const [shown, setShown] = useState(true);
  const logout = useLogout();
  return (
    <>
      {shown ? <Rules hid={hid} /> : null}
      <button type="button" onClick={() => setShown(false)}>
        {'hide'}
      </button>
      <button type="button" onClick={() => logout.mutate({})}>
        {'sign-out'}
      </button>
    </>
  );
}

async function hidOf(fetch: FetchLike) {
  const me = (await (await fetch(new Request('http://app.test/api/v1/me'))).json()) as { households: { id: number }[] };
  return me.households[0]!.id;
}

describe('useStatementRules', () => {
  it('keeps the rules in memory only; logout drops them', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    const hid = await hidOf(mock.fetch);
    const categories = (await (await mock.fetch(new Request(`http://app.test/api/v1/households/${hid}/categories`))).json()) as { items: { id: number; kind: string }[] };
    const food = categories.items.find((c) => c.kind === 'expense')!;
    await mock.fetch(
      new Request(`http://app.test/api/v1/households/${hid}/statement-rules`, { method: 'POST', body: JSON.stringify({ kind: 'expense', match: 'exact', text: 'Sinov doʻkoni', categoryId: food.id }) }),
    );
    const { queryClient } = renderWithApp(<Probe hid={hid} />, mock.fetch);
    expect(await screen.findByText('rules:1')).toBeInTheDocument();

    // A refused write reads the list again (it may have moved elsewhere) and changes nothing here.
    const before = mock.find('GET', /\/statement-rules$/).length;
    await user.click(screen.getByRole('button', { name: 'save-bad' }));
    await waitFor(() => expect(mock.find('GET', /\/statement-rules$/).length).toBe(before + 1));
    expect(mock.find('POST', /\/statement-rules$/).at(-1)).toMatchObject({ status: 422 });
    expect(screen.getByText('rules:1')).toBeInTheDocument();

    for (const store of [localStorage, sessionStorage]) expect(JSON.stringify({ ...store })).not.toContain('Sinov');
    await user.click(screen.getByRole('button', { name: 'hide' }));
    expect(queryClient.getQueryData(statementRuleKeys.list(hid))).toHaveLength(1);
    await user.click(screen.getByRole('button', { name: 'sign-out' }));
    await waitFor(() => expect(queryClient.getQueryCache().find({ queryKey: statementRuleKeys.list(hid) })).toBeUndefined());
  });
});
