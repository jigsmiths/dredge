import { render, screen } from "@testing-library/svelte";
import { expect, test } from "vitest";
import type { Job } from "./api";
import CurrentJobs from "./CurrentJobs.svelte";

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

test("a running job lists its downloads in flight and its latest log line", () => {
  render(CurrentJobs, {
    props: {
      loaded: true,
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

test("a queued job says how many jobs are ahead of it", () => {
  render(CurrentJobs, {
    props: {
      loaded: true,
      jobs: [job({ id: 3, status: "queued", total: 0, counts: {} }), job({ id: 1 }), job({ id: 2 })],
    },
  });
  expect(screen.getByText("waits for 2 jobs ahead of it")).toBeTruthy();
});
