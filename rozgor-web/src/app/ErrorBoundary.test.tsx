import { describe, expect, it, vi } from 'vitest';
import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter, Route, Routes } from 'react-router';
import { App } from './App';
import { AppErrorBoundary } from './ErrorBoundary';
import type { FetchLike } from '../api/client';
import { uz } from '../i18n/uz';
import { recordingMock, renderWithApp } from '../test/render';

describe('absurd numbers and rendering errors', () => {
  it('an out-of-range balance renders as an approximate amount instead of blanking the app', async () => {
    const mock = recordingMock();
    // The server bounds balances, but the client must survive a value past 2^53 anyway.
    const huge: FetchLike = async (req) => {
      const res = await mock.fetch(req);
      if (req.method !== 'GET' || !new URL(req.url).pathname.endsWith('/accounts')) return res;
      const body = (await res.json()) as { items: { name: string; balanceMinor: number }[] };
      const text = JSON.stringify(body).replace(/"balanceMinor":-?\d+/, '"balanceMinor":1152921504606846976');
      return new Response(text, { status: 200, headers: { 'Content-Type': 'application/json' } });
    };
    renderWithApp(<App />, huge, undefined, '/accounts');
    expect(await screen.findByRole('heading', { name: uz['accounts.mine'] })).toBeInTheDocument();
    // (Testing Library normalises the no-break spaces to plain spaces.)
    expect(screen.getAllByText(/≈11 529 215 046 068 470 soʻm/).length).toBeGreaterThan(0);
    expect(screen.queryByText(uz['crash.title'])).not.toBeInTheDocument();
  });

  it('a screen that throws shows a calm recovery screen; "go home" recovers', async () => {
    const user = userEvent.setup();
    const spy = vi.spyOn(console, 'error').mockImplementation(() => {});
    function Broken(): never {
      throw new Error('boom');
    }
    render(
      <MemoryRouter initialEntries={['/broken']}>
        <AppErrorBoundary>
          <Routes>
            <Route path="/" element={<h1>Home</h1>} />
            <Route path="/broken" element={<Broken />} />
          </Routes>
        </AppErrorBoundary>
      </MemoryRouter>,
      // React retries a failed concurrent render once and reports that as "recoverable": expected here.
      { onRecoverableError: () => {} },
    );
    const alert = screen.getByRole('alert');
    expect(within(alert).getByRole('heading', { name: uz['crash.title'] })).toBeInTheDocument();
    expect(within(alert).getByRole('button', { name: uz['crash.reload'] })).toBeInTheDocument();
    await user.click(within(alert).getByRole('button', { name: uz['crash.home'] }));
    expect(await screen.findByRole('heading', { name: 'Home' })).toBeInTheDocument();
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    spy.mockRestore();
  });
});
