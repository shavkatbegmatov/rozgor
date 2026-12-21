import { useInfiniteQuery, useMutation, useQuery, useQueryClient, type QueryClient } from '@tanstack/react-query';
import { useApi } from '../../api/ApiContext';
import { ApiError, unwrap } from '../../api/errors';
import { ledgerKeys } from '../../api/ledger';
import { refreshUpcoming } from '../../api/planning';
import type {
  Circle,
  CircleCreate,
  CircleHouseholdPatch,
  CircleInviteCreated,
  CirclePatch,
  GapCreate,
  GapDetail,
  GapPaymentCreate,
  GapUpdate,
  PotCreate,
  PotDetail,
  PotEntry,
  PotEntryCreate,
  PotEntryPatch,
  PotListState,
  PotRecord,
  GapRecord,
  PotUpdate,
} from '../../api/types';

/**
 * Circle reads and writes (lazy chunk). Everything lives under ['circles', …]: a write refreshes the
 * circle it touched in the background — never awaited in onSuccess, so the caller can navigate on
 * the server's answer at once (see refreshLedger in api/ledger.ts). A write that also recorded into
 * a household's own ledger (`record`) refreshes that ledger too.
 */
export const circleKeys = {
  all: ['circles'] as const,
  list: ['circles', 'list'] as const,
  overview: ['circles', 'overview'] as const,
  one: (id: number) => ['circles', id] as const,
  invites: (id: number) => ['circles', id, 'invites'] as const,
  pots: (id: number, state: PotListState) => ['circles', id, 'pots', state] as const,
  pot: (id: number, potId: number) => ['circles', id, 'pot', potId] as const,
  entries: (id: number, potId: number) => ['circles', id, 'pot', potId, 'entries'] as const,
  entry: (id: number, potId: number, entryId: number) => ['circles', id, 'pot', potId, 'entry', entryId] as const,
  gaps: (id: number, state: PotListState) => ['circles', id, 'gaps', state] as const,
  gap: (id: number, gapId: number) => ['circles', id, 'gap', gapId] as const,
};

const cid = (circleId: number) => ({ path: { circleId } });
const pid = (circleId: number, potId: number) => ({ path: { circleId, potId } });

function refreshCircle(queryClient: QueryClient, circleId: number) {
  void queryClient.invalidateQueries({ queryKey: circleKeys.one(circleId) });
  void queryClient.invalidateQueries({ queryKey: circleKeys.list });
  void queryClient.invalidateQueries({ queryKey: circleKeys.overview });
  // Gap rounds and payments are «Yaqin toʻlovlar» rows of whichever of my households take part.
  void refreshUpcoming(queryClient);
}

function refreshLedger(queryClient: QueryClient, hid: number | null | undefined) {
  if (hid) void queryClient.invalidateQueries({ queryKey: ledgerKeys.all(hid) });
}

// ── Reads ──────────────────────────────────────────────────────────────────

export function useCircles(enabled = true) {
  const { client } = useApi();
  return useQuery({
    queryKey: circleKeys.list,
    queryFn: async () => unwrap(await client.GET('/api/v1/circles')).items,
    staleTime: 30_000,
    enabled,
  });
}

export function useCircle(id: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useQuery({
    queryKey: circleKeys.one(id),
    queryFn: async () => unwrap(await client.GET('/api/v1/circles/{circleId}', { params: cid(id) })),
    // The list already has it: show that at once, refetch in the background.
    initialData: () => queryClient.getQueryData<Circle[]>(circleKeys.list)?.find((c) => c.id === id),
    initialDataUpdatedAt: () => queryClient.getQueryState(circleKeys.list)?.dataUpdatedAt,
    staleTime: 15_000,
    enabled: Number.isSafeInteger(id) && id > 0,
  });
}

export function usePots(circleId: number, state: PotListState, enabled = true) {
  const { client } = useApi();
  return useQuery({
    queryKey: circleKeys.pots(circleId, state),
    queryFn: async () => unwrap(await client.GET('/api/v1/circles/{circleId}/pots', { params: { ...cid(circleId), query: { state } } })).items,
    staleTime: 15_000,
    enabled,
  });
}

export function usePot(circleId: number, potId: number) {
  const { client } = useApi();
  return useQuery({
    queryKey: circleKeys.pot(circleId, potId),
    queryFn: async () => unwrap(await client.GET('/api/v1/circles/{circleId}/pots/{potId}', { params: pid(circleId, potId) })),
    staleTime: 10_000,
    enabled: Number.isSafeInteger(potId) && potId > 0,
  });
}

export function usePotEntries(circleId: number, potId: number, enabled = true) {
  const { client } = useApi();
  return useInfiniteQuery({
    queryKey: circleKeys.entries(circleId, potId),
    initialPageParam: null as string | null,
    queryFn: async ({ pageParam }) =>
      unwrap(
        await client.GET('/api/v1/circles/{circleId}/pots/{potId}/entries', {
          params: { ...pid(circleId, potId), query: { limit: 50, ...(pageParam ? { cursor: pageParam } : {}) } },
        }),
      ),
    getNextPageParam: (last) => last.nextCursor ?? undefined,
    staleTime: 10_000,
    enabled,
  });
}

/**
 * Home in one request (contract: getCirclesOverview): transfers awaiting my decision and my
 * non-zero positions in open pots per circle and currency. Empty lists for users without circles.
 */
export function useCirclesOverview(enabled = true) {
  const { client } = useApi();
  return useQuery({
    queryKey: circleKeys.overview,
    queryFn: async () => unwrap(await client.GET('/api/v1/circles/overview')),
    staleTime: 15_000,
    enabled,
  });
}

export function usePotEntry(circleId: number, potId: number, entryId: number, enabled = true) {
  const { client } = useApi();
  return useQuery({
    queryKey: circleKeys.entry(circleId, potId, entryId),
    queryFn: async () =>
      unwrap(await client.GET('/api/v1/circles/{circleId}/pots/{potId}/entries/{entryId}', { params: { path: { circleId, potId, entryId } } })),
    enabled: enabled && Number.isSafeInteger(entryId) && entryId > 0,
  });
}

export function useCircleInvites(circleId: number, enabled: boolean) {
  const { client } = useApi();
  return useQuery({
    queryKey: circleKeys.invites(circleId),
    queryFn: async () => unwrap(await client.GET('/api/v1/circles/{circleId}/invites', { params: cid(circleId) })).items,
    enabled,
  });
}

// ── Circles ────────────────────────────────────────────────────────────────

export function useCreateCircle() {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: CircleCreate): Promise<Circle> => unwrap(await client.POST('/api/v1/circles', { body })),
    onSuccess: (circle) => {
      queryClient.setQueryData(circleKeys.one(circle.id), circle);
      queryClient.setQueryData<Circle[]>(circleKeys.list, (list) => (list ? [...list.filter((c) => c.id !== circle.id), circle] : list));
      void queryClient.invalidateQueries({ queryKey: circleKeys.list });
    },
  });
}

export function useUpdateCircle(circleId: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: CirclePatch): Promise<Circle> => unwrap(await client.PATCH('/api/v1/circles/{circleId}', { params: cid(circleId), body })),
    onSuccess: (circle) => {
      queryClient.setQueryData(circleKeys.one(circleId), circle);
      void queryClient.invalidateQueries({ queryKey: circleKeys.list });
      // An archived circle's gaps leave «Yaqin toʻlovlar».
      void refreshUpcoming(queryClient);
    },
  });
}

export function useUpdateCircleHousehold(circleId: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ householdId, body }: { householdId: number; body: CircleHouseholdPatch }): Promise<Circle> =>
      unwrap(await client.PATCH('/api/v1/circles/{circleId}/households/{householdId}', { params: { path: { circleId, householdId } }, body })),
    onSuccess: (circle) => {
      queryClient.setQueryData(circleKeys.one(circleId), circle);
      void queryClient.invalidateQueries({ queryKey: circleKeys.list });
      // The name in the circle is a gap row's recipient in «Yaqin toʻlovlar».
      void refreshUpcoming(queryClient);
    },
  });
}

/** Removes a household from the circle; `self`: the household is one of mine and the circle may vanish. */
export function useLeaveCircle(circleId: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ householdId }: { householdId: number; self: boolean }) => {
      unwrap(await client.DELETE('/api/v1/circles/{circleId}/households/{householdId}', { params: { path: { circleId, householdId } } }));
    },
    onSuccess: (_v, { self }) => {
      // Leaving may make the circle invisible (404): drop it instead of refetching under the screen.
      if (self) queryClient.removeQueries({ queryKey: circleKeys.one(circleId) });
      else void queryClient.invalidateQueries({ queryKey: circleKeys.one(circleId) });
      void queryClient.invalidateQueries({ queryKey: circleKeys.list });
      void queryClient.invalidateQueries({ queryKey: circleKeys.overview });
      void refreshUpcoming(queryClient);
    },
  });
}

export function useCreateCircleInvite(circleId: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: { expiresInHours: number; maxUses: number }): Promise<CircleInviteCreated> =>
      unwrap(await client.POST('/api/v1/circles/{circleId}/invites', { params: cid(circleId), body })),
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: circleKeys.invites(circleId) }),
  });
}

export function useRevokeCircleInvite(circleId: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (inviteId: number) => {
      unwrap(await client.DELETE('/api/v1/circles/{circleId}/invites/{inviteId}', { params: { path: { circleId, inviteId } } }));
    },
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: circleKeys.invites(circleId) }),
  });
}

// ── Pots ───────────────────────────────────────────────────────────────────

export function useCreatePot(circleId: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: PotCreate): Promise<PotDetail> => unwrap(await client.POST('/api/v1/circles/{circleId}/pots', { params: cid(circleId), body })),
    onSuccess: (pot) => {
      queryClient.setQueryData(circleKeys.pot(circleId, pot.id), pot);
      refreshCircle(queryClient, circleId);
    },
  });
}

export function useUpdatePot(circleId: number, potId: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: PotUpdate): Promise<PotDetail> => unwrap(await client.PATCH('/api/v1/circles/{circleId}/pots/{potId}', { params: pid(circleId, potId), body })),
    onSuccess: (pot) => {
      queryClient.setQueryData(circleKeys.pot(circleId, potId), pot);
      refreshCircle(queryClient, circleId);
    },
    onError: (error) => {
      // 422 archived, or 409 when reopening a pot one of whose households has left: refetch.
      if (error instanceof ApiError && (error.code === 'archived' || error.code === 'conflict')) refreshCircle(queryClient, circleId);
    },
  });
}

// ── Entries ────────────────────────────────────────────────────────────────

/** Entry writes: the pot's positions change, so the whole circle refreshes (lists carry `myNetMinor`). */
export function useCreatePotEntry(circleId: number, potId: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    // 200 instead of 201: this `clientId` was saved before — `replayed`, with what was saved then.
    mutationFn: async (body: PotEntryCreate): Promise<{ entry: PotEntry; replayed: boolean }> => {
      const result = await client.POST('/api/v1/circles/{circleId}/pots/{potId}/entries', { params: pid(circleId, potId), body });
      return { entry: unwrap(result), replayed: result.response.status === 200 };
    },
    onSuccess: ({ entry }, body) => {
      refreshCircle(queryClient, circleId);
      if (body.record) refreshLedger(queryClient, entry.fromHouseholdId);
    },
    onError: (error) => {
      if (error instanceof ApiError && error.code === 'archived') refreshCircle(queryClient, circleId);
    },
  });
}

export function useUpdatePotEntry(circleId: number, potId: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ id, body }: { id: number; body: PotEntryPatch }): Promise<PotEntry> =>
      unwrap(await client.PATCH('/api/v1/circles/{circleId}/pots/{potId}/entries/{entryId}', { params: { path: { circleId, potId, entryId: id } }, body })),
    onSuccess: () => refreshCircle(queryClient, circleId),
    onError: (error) => {
      if (error instanceof ApiError && error.code === 'archived') refreshCircle(queryClient, circleId);
    },
  });
}

export function useDeletePotEntry(circleId: number, potId: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (id: number) => {
      unwrap(await client.DELETE('/api/v1/circles/{circleId}/pots/{potId}/entries/{entryId}', { params: { path: { circleId, potId, entryId: id } } }));
    },
    onSuccess: (_v, id) => {
      // Everything but the deleted entry itself: the edit screen being left must not refetch it (404).
      const gone = circleKeys.entry(circleId, potId, id);
      void queryClient.invalidateQueries({ queryKey: circleKeys.one(circleId), predicate: (q) => !gone.every((part, i) => q.queryKey[i] === part) });
      void queryClient.invalidateQueries({ queryKey: circleKeys.list });
      void queryClient.invalidateQueries({ queryKey: circleKeys.overview });
      // A deleted gap payment puts its round back among «Yaqin toʻlovlar».
      void refreshUpcoming(queryClient);
    },
  });
}

export function useConfirmPotEntry(circleId: number, potId: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    // `updatedAt`: the entry as shown — if it changed since, the server answers 409. `record` (a
    // pot) and `gapRecord` (a gap's payment) only with an acceptance (with a rejection: 422).
    mutationFn: async ({
      id,
      accept,
      updatedAt,
      record,
      gapRecord,
    }: {
      id: number;
      accept: boolean;
      updatedAt: string;
      record?: PotRecord;
      gapRecord?: GapRecord;
    }): Promise<PotEntry> =>
      unwrap(
        await client.POST('/api/v1/circles/{circleId}/pots/{potId}/entries/{entryId}/confirm', {
          params: { path: { circleId, potId, entryId: id } },
          body: accept && record ? { accept, updatedAt, record } : accept && gapRecord ? { accept, updatedAt, gapRecord } : { accept, updatedAt },
        }),
      ),
    onSuccess: (entry, { record, gapRecord }) => {
      refreshCircle(queryClient, circleId);
      if (record || gapRecord) refreshLedger(queryClient, entry.toHouseholdId);
    },
    // 409: decided elsewhere (another device, the bot, another adult of that household): refetch.
    onError: (error) => {
      if (error instanceof ApiError && (error.code === 'conflict' || error.code === 'archived')) refreshCircle(queryClient, circleId);
    },
  });
}

// ── Gaps (navbatli jamgʻarma) ──────────────────────────────────────────────

const gid = (circleId: number, gapId: number) => ({ path: { circleId, gapId } });

export function useGaps(circleId: number, state: PotListState, enabled = true) {
  const { client } = useApi();
  return useQuery({
    queryKey: circleKeys.gaps(circleId, state),
    queryFn: async () => unwrap(await client.GET('/api/v1/circles/{circleId}/gaps', { params: { ...cid(circleId), query: { state } } })).items,
    staleTime: 15_000,
    enabled,
  });
}

export function useGap(circleId: number, gapId: number) {
  const { client } = useApi();
  return useQuery({
    queryKey: circleKeys.gap(circleId, gapId),
    queryFn: async () => unwrap(await client.GET('/api/v1/circles/{circleId}/gaps/{gapId}', { params: gid(circleId, gapId) })),
    staleTime: 10_000,
    enabled: Number.isSafeInteger(gapId) && gapId > 0,
  });
}

export function useCreateGap(circleId: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: GapCreate): Promise<GapDetail> => unwrap(await client.POST('/api/v1/circles/{circleId}/gaps', { params: cid(circleId), body })),
    onSuccess: (gap) => {
      queryClient.setQueryData(circleKeys.gap(circleId, gap.id), gap);
      refreshCircle(queryClient, circleId);
    },
  });
}

export function useUpdateGap(circleId: number, gapId: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: GapUpdate): Promise<GapDetail> => unwrap(await client.PATCH('/api/v1/circles/{circleId}/gaps/{gapId}', { params: gid(circleId, gapId), body })),
    onSuccess: (gap) => {
      queryClient.setQueryData(circleKeys.gap(circleId, gapId), gap);
      refreshCircle(queryClient, circleId);
    },
    onError: (error) => {
      // A round locked meanwhile, a closed gap, a household that left: show the gap as it is now.
      if (error instanceof ApiError && (error.code === 'archived' || error.code === 'conflict' || error.code === 'validation_failed')) refreshCircle(queryClient, circleId);
    },
  });
}

/** "Toʻladim": a transfer to the round's recipient. 200 — this household's payment was already there. */
export function useCreateGapPayment(circleId: number, gapId: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: GapPaymentCreate): Promise<{ entry: PotEntry; replayed: boolean }> => {
      const result = await client.POST('/api/v1/circles/{circleId}/gaps/{gapId}/payments', { params: gid(circleId, gapId), body });
      return { entry: unwrap(result), replayed: result.response.status === 200 };
    },
    // A gap payment is written into the household ledger only with `record` (a transfer to its
    // gap account): then that household's accounts refresh too.
    onSuccess: (_, body) => {
      refreshCircle(queryClient, circleId);
      if (body.record) refreshLedger(queryClient, body.fromHouseholdId);
    },
    onError: (error) => {
      // A closed gap, or a queue that moved since the round was shown: show the gap as it is now.
      if (error instanceof ApiError && (error.code === 'archived' || error.code === 'conflict')) refreshCircle(queryClient, circleId);
    },
  });
}
