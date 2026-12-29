import { vi } from "vitest";
import type { Job, JobDetail, RecConfig, RecStatus, SessionStatus } from "../api";

export const fakeApi = {
  list: vi.fn<() => Promise<Job[]>>(),
  get: vi.fn<(id: number) => Promise<JobDetail>>(),
  submit: vi.fn(),
  search: vi.fn(),
  searchLyrics: vi.fn(),
  submitTrack: vi.fn(),
  retry: vi.fn(),
  cancel: vi.fn(),
  remove: vi.fn(),
  wanted: vi.fn(),
  want: vi.fn(),
  checkWanted: vi.fn(),
  checkWantedTrack: vi.fn(),
  unwant: vi.fn(),
  recs: vi.fn<() => Promise<RecConfig>>(),
  recStatus: vi.fn<() => Promise<RecStatus>>(),
  recCheck: vi.fn(),
  recRebuild: vi.fn(),
  saveRecSettings: vi.fn(),
  wantSettings: vi.fn(),
  saveWantSettings: vi.fn(),
  saveRecUser: vi.fn(),
  removeRecUser: vi.fn(),
  session: vi.fn<() => Promise<SessionStatus>>(),
  saveSession: vi.fn<(s: string) => Promise<SessionStatus>>(),
  clearSession: vi.fn(),
};

export const doneJob: JobDetail = {
  id: 7,
  url: "https://open.spotify.com/playlist/abc",
  kind: "playlist",
  name: "Road trip",
  status: "done",
  created_at: "2026-12-01T10:00:00Z",
  finished_at: "2026-12-01T10:05:00Z",
  total: 1,
  counts: { done: 1 },
  tracks: [{ pos: 1, title: "Song", artists: ["Artist"], status: "done", bytes: 1 << 20 }],
  events: [],
};

export const recConfig = (): RecConfig => ({
  ready: "",
  types: ["weekly-discovery", "daily-discovery"],
  settings: { grace_days: 14, dry_run: false, check_interval: "6h" },
  users: [{ id: 3, navidrome_user: "sam", listenbrainz_user: "samlb", follow: ["weekly-discovery"] }],
});

export const recStatus = (): RecStatus => ({
  ready: "",
  on: true,
  dry_run: false,
  grace_days: 14,
  users: [],
  provisional: 0,
  kept: 0,
  trash: 0,
  due: [],
  unindexed: 0,
});

export function reset() {
  for (const f of Object.values(fakeApi)) f.mockReset();
  fakeApi.list.mockResolvedValue([]);
  fakeApi.wanted.mockResolvedValue([]);
  fakeApi.get.mockResolvedValue(doneJob);
  fakeApi.recs.mockImplementation(async () => recConfig());
  fakeApi.recStatus.mockImplementation(async () => recStatus());
  fakeApi.wantSettings.mockImplementation(async () => ({ scheduled: true, check_interval: "24h0m0s" }));
  fakeApi.session.mockResolvedValue({ state: "none" });
  vi.stubGlobal("fetch", vi.fn(async () => ({ json: async () => ({ version: "dev" }) })));
}
