import { describe, expect, it } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import { uz } from '../../i18n/uz';
import { monthBounds, monthKey, monthOf } from '../../lib/dates';
import { recordingMock, renderWithApp } from '../../test/render';

const listRequests = (mock: ReturnType<typeof recordingMock>) => mock.find('GET', /\/transactions$/);

describe('history', () => {
  it('groups by day and loads the next page with the cursor', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    renderWithApp(<App />, mock.fetch, undefined, '/history');

    expect(await screen.findByRole('heading', { name: uz['date.today'] })).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: uz['date.yesterday'] })).toBeInTheDocument();
    const first = listRequests(mock).at(-1)!;
    expect(first.query.get('limit')).toBe('50');
    expect(first.query.has('cursor')).toBe(false);
    const firstPage = first.response as { items: unknown[]; nextCursor: string | null };
    expect(firstPage.items).toHaveLength(50);
    expect(firstPage.nextCursor).not.toBeNull();
    const rowsBefore = screen.getAllByRole('link', { name: /./ }).filter((a) => a.getAttribute('href')?.startsWith('/tx/')).length;

    await user.click(screen.getByRole('button', { name: uz['history.loadMore'] }));
    await waitFor(() => expect(listRequests(mock).some((r) => r.query.get('cursor') === firstPage.nextCursor)).toBe(true));
    await waitFor(() => {
      const rows = screen.getAllByRole('link').filter((a) => a.getAttribute('href')?.startsWith('/tx/')).length;
      expect(rows).toBeGreaterThan(rowsBefore);
    });
  });

  it('passes filters to the API (month as zone bounds) and clears them from a chip', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    const month = monthOf(new Date(), 'Asia/Tashkent');
    renderWithApp(<App />, mock.fetch, undefined, `/history?type=expense&month=${monthKey(month)}`);

    await screen.findByRole('button', { name: uz['history.removeFilter'].replace('{name}', uz['tx.type.expense']) });
    await waitFor(() => expect(listRequests(mock).length).toBeGreaterThan(0));
    const query = listRequests(mock).at(-1)!.query;
    const bounds = monthBounds(month, 'Asia/Tashkent');
    expect(query.get('type')).toBe('expense');
    expect(query.get('from')).toBe(bounds.from);
    expect(query.get('to')).toBe(bounds.to);
    const page = listRequests(mock).at(-1)!.response as { items: { type: string }[] };
    expect(page.items.every((tx) => tx.type === 'expense')).toBe(true);

    await user.click(screen.getByRole('button', { name: uz['history.removeFilter'].replace('{name}', uz['tx.type.expense']) }));
    await waitFor(() => expect(listRequests(mock).at(-1)!.query.has('type')).toBe(false));
    expect(listRequests(mock).at(-1)!.query.get('from')).toBe(bounds.from);
  });

  it('filters by account, category and member from the filter sheet', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    renderWithApp(<App />, mock.fetch, undefined, '/history');
    await screen.findByRole('heading', { name: uz['date.today'] });

    await user.click(screen.getByRole('button', { name: uz['history.filters'] }));
    const sheet = await screen.findByRole('dialog', { name: uz['history.filters'] });
    await user.selectOptions(within(sheet).getByLabelText(uz['history.filter.account']), within(sheet).getByRole('option', { name: 'Uzcard' }));
    await user.selectOptions(within(sheet).getByLabelText(uz['history.filter.member']), within(sheet).getByRole('option', { name: 'Jasur' }));
    await user.selectOptions(within(sheet).getByLabelText(uz['history.filter.category']), within(sheet).getByRole('option', { name: 'Kommunal' }));
    await user.click(within(sheet).getByRole('button', { name: uz['history.showResults'] }));

    await waitFor(() => {
      const q = listRequests(mock).at(-1)!.query;
      expect(q.get('accountId')).not.toBeNull();
      expect(q.get('memberId')).not.toBeNull();
      expect(q.get('categoryId')).not.toBeNull();
    });
    const page = listRequests(mock).at(-1)!.response as { items: { note: string }[] };
    expect(page.items.length).toBeGreaterThan(0);
    expect(page.items.every((tx) => ['Hududgaz', 'elektr energiya'].includes(tx.note))).toBe(true);
  });

  it('searches notes with a debounce', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    renderWithApp(<App />, mock.fetch, undefined, '/history');
    await screen.findByRole('heading', { name: uz['date.today'] });
    await user.type(screen.getByRole('searchbox', { name: uz['history.search'] }), 'kechki');
    await waitFor(() => expect(listRequests(mock).at(-1)!.query.get('q')).toBe('kechki'), { timeout: 2000 });
    // The 23:30 entry from two days ago is shown with its local time.
    expect(await screen.findByText(/23:30/)).toBeInTheDocument();
    expect(listRequests(mock).filter((r) => r.query.has('q') && r.query.get('q') !== 'kechki')).toHaveLength(0);
  });

  it('"Filtrlarni tozalash" also clears the search box, and the debounce does not bring it back', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    renderWithApp(<App />, mock.fetch, undefined, '/history?q=hech-narsa-yoq');
    const search = await screen.findByRole('searchbox', { name: uz['history.search'] });
    expect(search).toHaveValue('hech-narsa-yoq');
    await user.click(await screen.findByRole('button', { name: uz['history.clearFilters'] }));

    await waitFor(() => expect(search).toHaveValue(''));
    await screen.findByRole('heading', { name: uz['date.today'] });
    // Longer than the 350 ms debounce: q must not be re-applied.
    await new Promise((r) => setTimeout(r, 500));
    expect(listRequests(mock).at(-1)!.query.has('q')).toBe(false);
    expect(search).toHaveValue('');
    expect(screen.queryByText(uz['history.emptyFiltered'])).not.toBeInTheDocument();
  });

  it('opens a transaction for editing and deletes it after confirmation', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    renderWithApp(<App />, mock.fetch, undefined, '/history');
    await screen.findByRole('heading', { name: uz['date.today'] });
    const row = screen.getAllByRole('link').find((a) => a.getAttribute('href')?.startsWith('/tx/'))!;
    const id = row.getAttribute('href')!.slice(4);
    await user.click(row);

    await user.click(await screen.findByRole('button', { name: uz['tx.delete'] }));
    const dialog = await screen.findByRole('alertdialog', { name: uz['tx.deleteConfirmTitle'] });
    expect(mock.find('DELETE', /\/transactions\//)).toHaveLength(0);
    await user.click(within(dialog).getByRole('button', { name: uz['tx.delete'] }));
    await waitFor(() => expect(mock.find('DELETE', new RegExp(`/transactions/${id}$`))).toHaveLength(1));
    expect(await screen.findByRole('heading', { name: uz['history.title'] })).toBeInTheDocument();
    await waitFor(() => expect(screen.getAllByRole('link').some((a) => a.getAttribute('href') === `/tx/${id}`)).toBe(false));
  });

  it('shows opening and adjustment rows distinctly and edits them with amount, date and note only', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    renderWithApp(<App />, mock.fetch, undefined, `/history?type=adjustment`);
    const row = await screen.findByRole('link', { name: new RegExp(uz['tx.type.adjustment']) });
    expect(within(row).getByText(uz['tx.systemBadge'])).toBeInTheDocument();
    expect(within(row).getByText(/^−15 000 soʻm$/)).toBeInTheDocument();
    await user.click(row);

    expect(await screen.findByText(uz['tx.balanceEntryHint'])).toBeInTheDocument();
    expect(screen.queryByRole('radiogroup', { name: uz['tx.category'] })).not.toBeInTheDocument();
    expect(screen.queryByRole('radiogroup', { name: uz['tx.member'] })).not.toBeInTheDocument();
    const amount = screen.getByLabelText(uz['tx.amount']);
    expect(amount).toHaveValue('-15 000');
    await user.clear(amount);
    await user.type(amount, '-20000');
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(mock.find('PATCH', /\/transactions\//)).toHaveLength(1));
    expect(mock.find('PATCH', /\/transactions\//)[0]).toMatchObject({ body: { amountMinor: -2_000_000 }, status: 200 });
  });
});
