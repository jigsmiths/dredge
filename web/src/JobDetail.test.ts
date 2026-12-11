import { render, screen, within } from "@testing-library/svelte";
import { beforeEach, expect, test, vi } from "vitest";
import JobDetail from "./JobDetail.svelte";
import { doneJob, fakeApi, reset } from "./test/fake";

vi.mock("./api", async (orig) => ({
  ...(await orig<typeof import("./api")>()),
  api: (await import("./test/fake")).fakeApi,
}));

beforeEach(reset);

test("the log lists the job's events, newest first, with problems marked", async () => {
  fakeApi.get.mockResolvedValue({
    ...doneJob,
    events: [
      { seq: 1, at: "2026-12-01T10:00:00Z", msg: "started" },
      { seq: 2, at: "2026-12-01T10:00:01Z", title: "Song", msg: "attempt 1 of 3 failed: stream reset", problem: true },
    ],
  });
  render(JobDetail, { props: { id: 7 } });

  const log = await screen.findByRole("region", { name: "Job log" });
  const lines = within(log).getAllByRole("listitem");
  expect(lines.map((l) => l.textContent?.replace(/\s+/g, " ").trim())).toEqual([
    expect.stringMatching(/Song attempt 1 of 3 failed: stream reset$/),
    expect.stringMatching(/started$/),
  ]);
  expect(lines[0].classList.contains("error")).toBe(true);
  expect(fakeApi.get).toHaveBeenCalledWith(7, 0);
});

test("a track another job placed first says the library had it, not 0 B downloaded", async () => {
  fakeApi.get.mockResolvedValue({
    ...doneJob,
    tracks: [{ pos: 1, title: "Song", artists: ["Artist"], status: "done", bytes: 0 }],
  });
  render(JobDetail, { props: { id: 7 } });

  expect(await screen.findByText("already in the library")).toBeTruthy();
  expect(screen.queryByText(/downloaded, 0 B/)).toBeNull();
});

test("a track that arrived after the job moves out of the not fetched list", async () => {
  fakeApi.get.mockResolvedValue({
    ...doneJob,
    status: "partial",
    total: 3,
    counts: { have: 1, failed: 1, no_match: 1 },
    found_later: 1,
    tracks: [
      { pos: 1, title: "Had", artists: ["A"], status: "have" },
      { pos: 2, title: "Came", artists: ["A"], status: "failed", reason: "Monochrome needs a playback session", found_later: true },
      { pos: 3, title: "Never", artists: ["A"], status: "no_match", reason: "no FLAC on Soulseek fits: nothing found" },
    ],
  });
  render(JobDetail, { props: { id: 7 } });

  expect(await screen.findByText("Not fetched (1)")).toBeTruthy();
  expect(screen.getByText("Passed (2)")).toBeTruthy();
  const row = screen.getByText("Came").closest(".t")!;
  expect(row.textContent).toContain("found later");
  expect(row.textContent).not.toContain("Monochrome needs a playback session");
});

test("a playlist says how many of its tracks are in it", async () => {
  fakeApi.get.mockResolvedValue({
    ...doneJob,
    total: 3,
    counts: { have: 1, failed: 1, no_match: 1 },
    tracks: [
      { pos: 1, title: "Had", artists: ["A"], status: "have" },
      { pos: 2, title: "Came", artists: ["A"], status: "failed", found_later: true },
      { pos: 3, title: "Never", artists: ["A"], status: "no_match" },
    ],
  });
  render(JobDetail, { props: { id: 7 } });

  expect(await screen.findByText(/2 of 3 in the playlist/)).toBeTruthy();
});

test("a Spotify playlist says Navidrome gets it from a playlist file", async () => {
  render(JobDetail, { props: { id: 7 } });
  expect(await screen.findByText(/playlist file/)).toBeTruthy();
});

test("a recommendation mix does not mention a playlist file", async () => {
  fakeApi.get.mockResolvedValue({ ...doneJob, url: "dredge:mix/5", name: "Weekly" });
  render(JobDetail, { props: { id: 7 } });
  await screen.findByText("Weekly");
  expect(screen.queryByText(/playlist file/)).toBeNull();
});

test("a download with no bytes yet shows its latest log line", async () => {
  fakeApi.get.mockResolvedValue({
    ...doneJob,
    status: "running",
    finished_at: undefined,
    started_at: "2026-12-01T10:00:00Z",
    counts: { downloading: 1 },
    tracks: [{ pos: 1, title: "Song", artists: ["Artist"], status: "downloading" }],
    events: [{ seq: 1, at: "2026-12-01T10:00:01Z", title: "Song", msg: "catalogue unavailable (HTTP 502), retrying in 3s", problem: true }],
  });
  render(JobDetail, { props: { id: 7 } });

  const row = (await screen.findByText("Song", { selector: "[data-track] span" })).closest("[data-track]")!;
  expect(row.textContent).toContain("catalogue unavailable (HTTP 502), retrying in 3s");
  expect(screen.getByText(/running for/)).toBeTruthy();
});
