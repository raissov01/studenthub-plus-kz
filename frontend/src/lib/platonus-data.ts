/* Platonus data + certificates: the browser side of /api/me/platonus/{data,sync,certificates,regions}
   (backend internal/platonus/live, docs/PLATONUS.md). Types and shaping: lib/platonus-view.ts. */
import { useEffect, useState } from 'react';
import { api, apiDownload, apiRead, ApiError, useAccount } from '@/lib/account';
import { useConfig } from '@/lib/config';
import { certBody, type PltServices, type CertApplication, type CertDraft, type CertState, type Gradebook, type PlatonusData } from '@/lib/platonus-view';
import type { Lang } from '@/lib/types';

/** the last snapshot; offline (or with the server down) the copy this account saved last time (lib/offline.ts) */
export const getPlatonusData = (lang: Lang, signal?: AbortSignal) => apiRead<PlatonusData>('/api/me/platonus/data', { lang, signal }).then(r => r.data);
/** a manual refresh: 202 {running}; 429 rate_limited (once per manualEvery seconds), 409 platonus_expired */
export const syncPlatonus = (lang: Lang) => api<{ running: boolean }>('/api/me/platonus/sync', { method: 'POST', body: {}, lang });

export interface CertList { perDay: number; usedToday: number; institute: string; serviceId: number; instituteSource?: 'platonus' | 'profile' | ''; profileInstitute?: string; cached: boolean; expired?: boolean; items: CertApplication[]; trackingRef?: string }
/** the gradebook of another term: read live at most once per 20 s per student, the stored copy otherwise (cached: true);
    429 when neither; 409 platonus_expired */
export interface GradebookTermResp { data: Gradebook; fetchedAt: string; cached: boolean; expired?: boolean }
export const getGradebookTerm = (year: number, term: number, lang: Lang, signal?: AbortSignal) =>
  api<GradebookTermResp>(`/api/me/platonus/gradebook?year=${year}&term=${term}`, { lang, cache: 'no-store', signal });
export const getServices = (lang: Lang, signal?: AbortSignal) => api<PltServices>('/api/me/platonus/services', { lang, signal });
export const getCertificates = (lang: Lang, signal?: AbortSignal, trackApplication?: number) =>
  api<CertList>(`/api/me/platonus/certificates${trackApplication == null ? '' : `?trackApplication=${trackApplication}`}`, { lang, cache: 'no-store', signal });
export const getRegions = (q: string, lang: Lang, signal?: AbortSignal) => api<{ items: { id: number; name: string; nameRu?: string; nameKz?: string }[] }>(`/api/me/platonus/regions?q=${encodeURIComponent(q)}`, { lang, cache: 'no-store', signal });
/** 201 {application, state}: state "pending" until KATU issues it (a few minutes); only ever called after the student's «Растау» */
export interface CertCreated { application?: CertApplication; applicationId?: number; state: CertState; trackingRef?: string }
/** `key` (Idempotency-Key header, 8-64 of [A-Za-z0-9_-]): one per confirmed form, reused when the same request is retried */
export const createCertificate = (d: CertDraft, key: string, lang: Lang) => api<CertCreated>('/api/me/platonus/certificates', { method: 'POST', body: certBody(d), headers: { 'idempotency-key': key }, lang });
export const downloadCertificate = (id: number, language: string, lang: Lang) => apiDownload(`/api/me/platonus/certificates/${id}/pdf?lang=${language}`, `spravka-${id}-${language}.pdf`, lang);

/** the seconds a 429 / error says to wait, for the «Жаңарту» button */
export const retryIn = (e: unknown) => (e instanceof ApiError ? e.retryAfter : 0);

/** polling of the certificate list while one is pending: every 20 s (the server refreshes the live list at most every 20 s), at most 3 minutes */
export const POLL_MS = 20_000;
export const POLL_MAX_MS = 180_000;

/** the cached Platonus snapshots, loaded in the browser when the account has a Platonus link (never in the static
    shell). `data` is null while loading, without a link or when the endpoint is off. */
export function usePlatonusData(lang: Lang): { data: PlatonusData | null; loading: boolean; error: ApiError | null; reload: () => void } {
  const cfg = useConfig();
  const acc = useAccount();
  const on = cfg.platonusConnect && !!acc.user && !acc.needsConsent;
  const [state, setState] = useState<{ data: PlatonusData | null; loading: boolean; error: ApiError | null }>({ data: null, loading: on, error: null });
  const [n, setN] = useState(0);
  useEffect(() => {
    if (!on) return;
    const ac = new AbortController();
    getPlatonusData(lang, ac.signal).then(
      data => { if (!ac.signal.aborted) setState({ data, loading: false, error: null }); },
      e => { if (!ac.signal.aborted) setState(s => ({ ...s, loading: false, error: e instanceof ApiError ? e : new ApiError(0, 'unknown', '') })); });
    return () => ac.abort();
  }, [on, lang, n]);
  return on ? { ...state, reload: () => setN(x => x + 1) } : { data: null, loading: false, error: null, reload: () => {} };
}
