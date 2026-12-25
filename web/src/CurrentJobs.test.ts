import { render, screen } from "@testing-library/svelte";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, test, vi } from "vitest";
import type { Job } from "./api";
import CurrentJobs from "./CurrentJobs.svelte";
import { doneJob, fakeApi, reset } from "./test/fake";
import UpNext from "./UpNext.svelte";

vi.mock("./api", async (orig) => ({
  ...(await orig<typeof import("./api")>()),
  api: (await import("./test/fake")).fakeApi,
}));

beforeEach(reset);

const job = (over: Partial<Job>): Job => ({
  id: 1,
  url: "https://open.spotify.com/playlist/abc",
  kind: "playlist",
  name: "Road trip",
  status: "running",
  created_at: "2026-12-01T10:00:00Z",
  total: 8,
  counts: { done: 2, downloading: 2, pending: 3, failed: 1 },
  ...over,
});
const queued = (id: number, name: string) => job({ id, name, status: "queued", total: 0, counts: {} });

test("a running job lists its downloads in flight and its latest log line", () => {
  render(CurrentJobs, {
    props: {
      onfail: vi.fn(),
      jobs: [
        job({
          activity: {
            downloading: [
              { pos: 1, title: "Barracuda", artists: ["Heart"], status: "downloading", bytes_done: 50, bytes_total: 200 },
              { pos: 2, title: "Uprising", artists: ["Muse"], status: "downloading" },
            ],
            recent: [
              { seq: 1, at: "2026-12-01T10:00:01Z", msg: "started" },
              { seq: 2, at: "2026-12-01T10:00:02Z", title: "Uprising", msg: "catalogue unavailable (HTTP 502), retrying in 3s", problem: true },
            ],
          },
        }),
      ],
    },
  });

  expect(screen.getByText("3 of 8 done, 2 downloading")).toBeTruthy();
  expect(screen.getByText("1 not fetched")).toBeTruthy();
  const bar = screen.getByRole("progressbar", { name: "Downloading Barracuda" });
  expect(bar.getAttribute("aria-valuenow")).toBe("50");
  expect(screen.getByText("Uprising").closest("[data-track]")?.textContent).toContain("starting");
  const last = screen.getByText("Uprising: catalogue unavailable (HTTP 502), retrying in 3s");
  expect(last.classList.contains("error")).toBe(true);
});

test("the job that started first is drawn track by track, and queued jobs are left out", async () => {
  fakeApi.get.mockResolvedValue({
    ...doneJob,
    id: 1,
    status: "running",
    total: 2,
    tracks: [
      { pos: 1, title: "Barracuda", artists: ["Heart"], status: "done", bytes: 1 << 20 },
      { pos: 2, title: "Uprising", artists: ["Muse"], status: "pending" },
    ],
  });
  const jobs = [queued(3, "Waiting"), job({ id: 2, name: "Second" }), job({ id: 1 })];
  render(CurrentJobs, { props: { jobs, onfail: vi.fn() } });

  expect(await screen.findByRole("img", { name: /2 tracks/ })).toBeTruthy();
  expect(fakeApi.get.mock.calls.every(([id]) => id === 1)).toBe(true);
  const names = [...document.querySelectorAll(".job .name")].map((e) => e.textContent);
  expect(names).toEqual(["Road trip", "Second"]);
});

test("a job still looking up its tracks says so", () => {
  render(CurrentJobs, { props: { jobs: [job({ status: "resolving", total: 0, counts: {} })], onfail: vi.fn() } });
  expect(screen.getByText("Looking up tracks and checking the library")).toBeTruthy();
});

test("the queue lists the next job on top and counts the jobs", () => {
  render(UpNext, { props: { jobs: [queued(5, "Last"), queued(3, "Next"), job({ id: 4 })] } });

  expect(screen.getByRole("heading", { name: "Up next (2)" })).toBeTruthy();
  expect(screen.getAllByRole("link").map((a) => a.textContent?.trim())).toEqual(["Next", "Last"]);
});

test("a long queue shows five jobs and more when asked", async () => {
  const user = userEvent.setup();
  render(UpNext, { props: { jobs: Array.from({ length: 12 }, (_, i) => queued(i + 1, `Job ${i + 1}`)) } });

  expect(screen.getAllByRole("link")).toHaveLength(5);
  await user.click(screen.getByRole("button", { name: "Show more" }));
  expect(screen.getAllByRole("link")).toHaveLength(12);
  expect(screen.queryByRole("button", { name: "Show more" })).toBeNull();
});

test("an empty queue says so", () => {
  render(UpNext, { props: { jobs: [job({})] } });
  expect(screen.getByText("Nothing queued.")).toBeTruthy();
});
