export type Job = {
  id: number;
  url: string;
  kind: string;
  name: string;
  origin?: "recommendation";
  status: "queued" | "resolving" | "running" | "done" | "partial" | "failed" | "cancelled";
  error?: string;
  created_at: string;
  started_at?: string;
  finished_at?: string;
  total: number;
  counts: Record<string, number>;
  found_later?: number;
  activity?: { downloading: Track[]; recent: LogEvent[] };
};

export type Track = {
  pos: number;
  title: string;
  artists: string[];
  album?: string;
  isrc?: string;
  status: string;
  path?: string;
  bytes?: number;
  reason?: string;
  found_later?: boolean;
  bytes_done?: number;
  bytes_total?: number;
};

export type LogEvent = { seq: number; at: string; title?: string; msg: string; problem?: boolean };

export type JobDetail = Job & { tracks: Track[]; events: LogEvent[] };

export type Wanted = {
  id: number;
  title: string;
  artists: string[];
  album?: string;
  duration_ms?: number;
  reason?: string;
  added_at: string;
  checked_at?: string;
};

export type SearchStatus =
  | { status: "new" | "have" | "wanted" }
  | { status: "downloaded" | "downloading" | "queued"; job_id: number };

export type Hit = { isrc: string; title: string; artists: string[]; duration_ms: number; lyric_match?: string } & SearchStatus;

export type SearchBy = "title" | "lyrics";

export type Song = { title: string; artist: string } & SearchStatus;

export type LyricHits = { hits: Hit[]; not_in_catalogue: Song[] };

export type SessionStatus = { state: "none" | "valid" | "expired" | "rejected"; expires?: string };

export type RecUser = { id: number; navidrome_user: string; listenbrainz_user: string; follow: string[] };

export type RecUserInput = {
  navidrome_user: string;
  navidrome_password: string;
  listenbrainz_user: string;
  follow: string[];
};

export type RecSettings = { grace_days: number; dry_run: boolean; check_interval: string };

export type WantSettings = { scheduled: boolean; check_interval: string };

export type RecConfig = { ready: string; types: string[]; settings: RecSettings; users: RecUser[] };

export type RecPlaylist = {
  type: string;
  playlist: string;
  name: string;
  navidrome_id?: string;
  synced: number;
  total: number;
  found_at: string;
  synced_at?: string;
};

export type RecStatus = {
  ready: string;
  on: boolean;
  checked_at?: string;
  dry_run: boolean;
  grace_days: number;
  users: (RecUser & { playlists: RecPlaylist[] })[];
  provisional: number;
  kept: number;
  trash: number;
  due: { path: string; unlisted_at: string; expires_at: string }[];
  unindexed: number;
};

export class Unauthorized extends Error {}

const keyName = "dredge-api-key";

export const apiKey = {
  get: () => localStorage.getItem(keyName) ?? "",
  set: (k: string) => localStorage.setItem(keyName, k),
  clear: () => localStorage.removeItem(keyName),
};

async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = {};
  const key = apiKey.get();
  if (key) headers["X-Api-Key"] = key;
  if (body !== undefined) headers["Content-Type"] = "application/json";
  const r = await fetch("/api" + path, {
    method,
    headers,
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (r.status === 401) throw new Unauthorized("API key needed");
  if (r.status === 204) return undefined as T;
  const data = await r.json().catch(() => ({}));
  if (!r.ok) throw new Error(data.error ?? `${r.status} ${r.statusText}`);
  return data as T;
}

export const api = {
  list: () => call<Job[]>("GET", "/jobs"),
  get: (id: number, since = 0) => call<JobDetail>("GET", `/jobs/${id}?since=${since}`),
  submit: (url: string) => call<Job>("POST", "/jobs", { url }),
  search: (q: string) => call<Hit[]>("GET", `/search?q=${encodeURIComponent(q)}`),
  searchLyrics: (q: string) => call<LyricHits>("GET", `/search?q=${encodeURIComponent(q)}&by=lyrics`),
  submitTrack: (h: Hit) =>
    call<Job>("POST", "/jobs", { isrc: h.isrc, title: h.title, artists: h.artists }),
  retry: (id: number) => call<Job>("POST", `/jobs/${id}/retry`),
  cancel: (id: number) => call<Job>("POST", `/jobs/${id}/cancel`),
  remove: (id: number) => call<void>("DELETE", `/jobs/${id}`),
  wanted: () => call<Wanted[]>("GET", "/wanted"),
  want: (title: string, artist: string) => call<void>("POST", "/wanted", { title, artists: [artist] }),
  checkWanted: () => call<void>("POST", "/wanted/check"),
  checkWantedTrack: (id: number) => call<void>("POST", `/wanted/${id}/check`),
  unwant: (id: number) => call<void>("DELETE", `/wanted/${id}`),
  wantSettings: () => call<WantSettings>("GET", "/wanted/settings"),
  saveWantSettings: (s: WantSettings) => call<WantSettings>("PUT", "/wanted/settings", s),
  recs: () => call<RecConfig>("GET", "/recs/settings"),
  recStatus: () => call<RecStatus>("GET", "/recs"),
  recCheck: () => call<void>("POST", "/recs/check"),
  recRebuild: (userId: number, type: string) => call<void>("POST", `/recs/users/${userId}/rebuild/${type}`),
  saveRecSettings: (s: RecSettings) => call<RecSettings>("PUT", "/recs/settings", s),
  saveRecUser: (u: RecUserInput, id?: number) =>
    id ? call<RecUser>("PUT", `/recs/users/${id}`, u) : call<RecUser>("POST", "/recs/users", u),
  removeRecUser: (id: number) => call<void>("DELETE", `/recs/users/${id}`),
  session: () => call<SessionStatus>("GET", "/monochrome/session"),
  saveSession: (session: string) => call<SessionStatus>("PUT", "/monochrome/session", { session }),
  clearSession: () => call<void>("DELETE", "/monochrome/session"),
};

export const active = (j: { status: string }) =>
  j.status === "queued" || j.status === "resolving" || j.status === "running";

export const isLink = (s: string) => /^(https?:\/\/|spotify:)/i.test(s.trim());

export function splitTitleArtist(text: string): { title: string; artist: string } {
  const by = text.match(/^(.+?)\s+by\s+(.+)$/i);
  if (by) return { title: by[1], artist: by[2] };
  const dash = text.match(/^(.+?)\s+[-\u{2013}]\s+(.+)$/u);
  if (dash) return { title: dash[2], artist: dash[1] };
  return { title: text, artist: "" };
}

export const jobLabel = (j: Job) =>
  j.name || j.url.replace(/^https:\/\/(open\.spotify\.com|listenbrainz\.org)\//, "");

export const count = (j: Job, k: string) => j.counts[k] ?? 0;

const problemStatuses = ["failed", "not_stocked", "lossy_only", "no_match", "ambiguous"];

export const problems = (j: Job) => problemStatuses.reduce((sum, k) => sum + count(j, k), 0);

export const isProblem = (t: Track) => problemStatuses.includes(t.status) && !t.found_later;

export function clock(ms: number): string {
  const s = Math.floor(ms / 1000);
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
}

const minutesPer = { h: 60, m: 1, s: 1 / 60 };

export function minutesFromGoDuration(duration: string): number {
  let total = 0;
  for (const [, n, unit] of duration.matchAll(/([\d.]+)(h|m|s)/g)) {
    total += Number(n) * minutesPer[unit as keyof typeof minutesPer];
  }
  return Math.round(total);
}

export function every(mins: number): string {
  if (mins === 1440) return "Every day";
  if (mins === 60) return "Every hour";
  return mins % 60 ? `Every ${mins} minutes` : `Every ${mins / 60} hours`;
}

export function size(n = 0): string {
  if (n >= 1 << 20) return (n / (1 << 20)).toFixed(1) + " MB";
  if (n >= 1 << 10) return (n / (1 << 10)).toFixed(1) + " KB";
  return n + " B";
}

export function left(iso: string): string {
  const mins = Math.max(0, Math.floor((new Date(iso).getTime() - Date.now()) / 60_000));
  return mins < 60 ? `${mins} min` : `${Math.floor(mins / 60)} h`;
}

export function ago(iso?: string): string {
  if (!iso) return "";
  const s = Math.max(0, (Date.now() - new Date(iso).getTime()) / 1000);
  if (s < 60) return "just now";
  if (s < 3600) return Math.floor(s / 60) + " min ago";
  if (s < 86400) return Math.floor(s / 3600) + " h ago";
  return new Date(iso).toLocaleDateString();
}
